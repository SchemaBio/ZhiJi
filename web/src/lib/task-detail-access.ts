import { canInterpretTask } from './task-interpretation';
import { getRuntimeApiBaseUrl, getRuntimeBackendFlavor } from './runtime-config';

export type TaskDetailAccess = 'allowed' | 'not_found' | 'unauthorized' | 'unavailable';

// Never derive the credential destination from an incoming Host header.
function taskApiBase(): string {
  const configured = process.env.ZHIJI_SERVER_API_URL || getRuntimeApiBaseUrl();
  if (/^https?:\/\//.test(configured)) return configured.replace(/\/+$/, '');
  const flavor = getRuntimeBackendFlavor();
  if (flavor === 'cuttlefish') {
    const host = process.env.NODE_ENV === 'production' ? 'cuttlefish' : '127.0.0.1';
    const port = process.env.NODE_ENV === 'production' ? '8080' : '8089';
    return `http://${host}:${port}${configured || '/api'}`;
  }
  const port = process.env.NODE_ENV === 'production' ? (process.env.PORT || '3002') : '8082';
  return `http://127.0.0.1:${port}${configured || '/api'}`;
}

export async function checkTaskDetailAccess(id: string, token: string): Promise<TaskDetailAccess> {
  const prefix = getRuntimeBackendFlavor() === 'cuttlefish' ? '/v1/zhiji' : '/v1';
  try {
    const response = await fetch(`${taskApiBase()}${prefix}/tasks/${encodeURIComponent(id)}`, {
      headers: { Authorization: `Bearer ${token}` },
      cache: 'no-store', redirect: 'manual', signal: AbortSignal.timeout(5000),
    });
    if (response.status === 401) return 'unauthorized';
    if (response.status === 403 || response.status === 404) return 'not_found';
    if (!response.ok) return 'unavailable';
    const body = await response.json();
    const task = body.data ?? body;
    if (!task || task.id !== id || typeof task.template !== 'string') return 'unavailable';
    return canInterpretTask(task) ? 'allowed' : 'not_found';
  } catch {
    return 'unavailable';
  }
}
