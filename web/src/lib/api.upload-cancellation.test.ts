import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, presignMultipartParts, isUploadCancelled, uploadPartToCOS, uploadToCOS } from './api';

class MockXMLHttpRequest {
  static instances: MockXMLHttpRequest[] = [];
  upload: { onprogress: ((event: ProgressEvent) => void) | null } = { onprogress: null };
  onload: (() => void) | null = null;
  onerror: (() => void) | null = null;
  onabort: (() => void) | null = null;
  status = 200;
  abortCalls = 0;
  sent = false;
  private readonly responseHeaders = new Map<string, string>([['ETag', '"etag-1"']]);

  constructor() {
    MockXMLHttpRequest.instances.push(this);
  }

  open() {}

  withCredentials = false;
  setRequestHeader = vi.fn();

  getResponseHeader(name: string) {
    return this.responseHeaders.get(name) ?? null;
  }

  send() {
    this.sent = true;
  }

  abort() {
    this.abortCalls += 1;
    this.onabort?.();
  }
}

describe('abortable COS uploads', () => {
  beforeEach(() => {
    window.__ZHIJI_CONFIG__ = {
      API_URL: '/api',
      BACKEND: 'cuttlefish',
      UPLOAD_ORIGINS: 'https://objects.example.test',
    };
  });

  afterEach(() => {
    vi.restoreAllMocks();
    document.cookie = 'csrf_token=; Max-Age=0; path=/';
    vi.unstubAllGlobals();
    MockXMLHttpRequest.instances = [];
    window.__ZHIJI_CONFIG__ = undefined;
  });

  it('binds local multipart URLs to the file and session, with credentials on the backend only', async () => {
    window.__ZHIJI_CONFIG__ = { API_URL: '/api', BACKEND: 'octopus' };
    document.cookie = 'csrf_token=fixture; path=/';
    const url = '/v1/upload/local/file/multipart/session/2';
    const post = vi.spyOn(api, 'post').mockResolvedValue({
      session_id: 'session', parts: [{ part_number: 2, url }],
    });
    const result = await presignMultipartParts('file', 'session', [2]);
    expect(result.parts[0].url).toBe('/api' + url);
    vi.stubGlobal('XMLHttpRequest', MockXMLHttpRequest);
    const promise = uploadPartToCOS(result.parts[0].url, new Blob(['part']));
    const xhr = MockXMLHttpRequest.instances[0];
    expect(xhr.withCredentials).toBe(true);
    expect(xhr.setRequestHeader).toHaveBeenCalledWith('X-CSRF-Token', 'fixture');
    xhr.onload?.();
    await expect(promise).resolves.toBe('"etag-1"');
    post.mockResolvedValue({ session_id: 'session', parts: [{ part_number: 2, url: url + '0' }] });
    await expect(presignMultipartParts('file', 'session', [2])).rejects.toThrow();
  });

  it('aborts an ordinary XHR immediately and reports a user cancellation', async () => {
    vi.stubGlobal('XMLHttpRequest', MockXMLHttpRequest);
    const controller = new AbortController();
    const promise = uploadToCOS(
      'https://objects.example.test/upload/object',
      new File(['payload'], 'sample.fastq'),
      undefined,
      controller.signal,
    );

    expect(MockXMLHttpRequest.instances).toHaveLength(1);
    controller.abort();

    const error = await promise.catch((reason: unknown) => reason);
    expect(isUploadCancelled(error)).toBe(true);
    expect(MockXMLHttpRequest.instances[0].abortCalls).toBe(1);
    expect(MockXMLHttpRequest.instances[0].sent).toBe(true);
  });

  it('aborts a multipart-part XHR without exposing a retryable network error', async () => {
    vi.stubGlobal('XMLHttpRequest', MockXMLHttpRequest);
    const controller = new AbortController();
    const promise = uploadPartToCOS(
      'https://objects.example.test/upload/part-1',
      new Blob(['part']),
      undefined,
      controller.signal,
    );

    controller.abort();

    const error = await promise.catch((reason: unknown) => reason);
    expect(isUploadCancelled(error)).toBe(true);
    expect(MockXMLHttpRequest.instances[0].abortCalls).toBe(1);
  });

  it('rejects presigned URLs that are not on the upload origin allowlist', async () => {
    vi.stubGlobal('XMLHttpRequest', MockXMLHttpRequest);
    await expect(uploadToCOS('https://evil.example/steal', new File(['x'], 'r1.fastq.gz'))).rejects.toThrow(
      /not allowed/,
    );
    expect(MockXMLHttpRequest.instances).toHaveLength(0);
  });
});
