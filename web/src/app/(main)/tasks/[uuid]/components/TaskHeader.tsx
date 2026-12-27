'use client';
import { pipelineDisplayName } from '@/lib/builtin-resources';
import { formatDateTime } from '@/lib/date-time';
import { useText } from '@/i18n/useText';
import { translateUI } from '@/i18n/text';

import { taskDisplayCreatedAt, taskDisplayStatus, taskStatusConfig, taskStatusClass } from '@/lib/task-presentation';
import { HoverHint } from '@/components/shared/HoverHint';

import * as React from 'react';
import { Tag } from '@/components/shared/Tag';
import { ArrowLeft, Clock, User } from 'lucide-react';
import type { AnalysisTaskDetail } from '../types';
import { TaskCostDetail } from '@/components/billing';

interface TaskHeaderProps {
  task: AnalysisTaskDetail;
  onBack: () => void;
  compact?: boolean;
  completionControl?: React.ReactNode;
}

export function TaskHeader({ task, onBack, compact = false, completionControl }: TaskHeaderProps) {
  const t = useText();
  const statusInfo = taskStatusConfig[taskDisplayStatus(task)];
  if (compact) return <div className="mb-2 flex min-w-0 flex-wrap items-center gap-2">
    <div className="flex w-full min-w-0 items-center gap-2 sm:w-auto sm:flex-1">
    <HoverHint content={t("tasks.backToTaskListcd3b22")}><button onClick={onBack} aria-label={t("tasks.backToTaskListcd3b22")}  className="shrink-0 rounded p-1.5 text-fg-muted hover:bg-canvas-subtle"><ArrowLeft className="h-4 w-4"/></button></HoverHint>
    <HoverHint content={translateUI(pipelineDisplayName(task.pipelineId ?? '', task.name || task.pipeline, t), t)}><h1  className="min-w-0 flex-1 truncate text-base font-semibold text-fg-default">{pipelineDisplayName(task.pipelineId ?? '', task.name || task.pipeline, t)}</h1></HoverHint>
    <Tag variant={statusInfo.variant} className={`yj-task-status-tag ${taskStatusClass(taskDisplayStatus(task))}`}>{translateUI(statusInfo.label, t)}</Tag>
    </div>
    <span className="hidden text-xs text-fg-muted md:inline">{pipelineDisplayName(task.pipelineId ?? '', task.pipeline, t)} · {task.pipelineVersion}</span>
    <HoverHint content={translateUI(task.id, t)}><span className="shrink-0 text-xs text-fg-muted sm:ml-auto" >{t("tasks.task6fda8e")}{task.id.substring(0,8)}</span></HoverHint>
    <TaskCostDetail taskId={task.id} status={task.status} compact/>
    {completionControl}
  </div>;

  return (
    <div className="mb-4">
      {/* 返回链接 */}
      <button
        onClick={onBack}
        className="text-sm text-fg-muted hover:text-fg-default mb-2 flex items-center gap-1 transition-colors"
      >
        <ArrowLeft className="w-4 h-4" />
        {t("tasks.backToTaskListcd3b22")}</button>

      {/* 任务标题 */}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">
          <h1 className="mb-2 text-xl font-semibold text-fg-default">{pipelineDisplayName(task.pipelineId ?? '', task.name || task.pipeline, t)}</h1>

          {/* 任务信息 */}
          <div className="flex flex-wrap items-center gap-x-6 gap-y-2 text-sm text-fg-muted">
            <div className="flex min-w-0 flex-wrap items-center gap-1">
              <span className="font-medium text-fg-default">{t("tasks.sample5be4cb")}</span>
              <span className="font-mono text-xs">{task.sampleId.substring(0, 8)}</span>
              <span className="text-fg-subtle">({task.internalId})</span>
            </div>

            <div className="flex min-w-0 flex-wrap items-center gap-1">
              <span className="font-medium text-fg-default">{t("tasks.analysisPipeline072d06")}</span>
              <span>{pipelineDisplayName(task.pipelineId ?? '', task.pipeline, t)}</span>
              <span className="text-fg-subtle">{task.pipelineVersion}</span>
            </div>

            <div className="flex min-w-0 flex-wrap items-center gap-1">
              <Clock className="w-3.5 h-3.5" />
              <span>{t("tasks.createdAtd28598")}{formatDateTime(taskDisplayCreatedAt(task))}</span>
            </div>

            <div className="flex min-w-0 flex-wrap items-center gap-1">
              <User className="w-3.5 h-3.5" />
              <span>{task.createdBy}</span>
            </div>

            {task.completedAt && (
              <div className="flex min-w-0 flex-wrap items-center gap-1">
                <span className="font-medium text-fg-default">{t("tasks.completedAt20d088")}</span>
                <span>{formatDateTime(task.completedAt)}</span>
              </div>
            )}
          </div>
        </div>

        {/* 任务ID */}
        <div className="text-right">
          <span className="text-xs text-fg-muted">{t("history.taskId6fd967")}</span>
          <HoverHint content={translateUI(task.id, t)}><div className="font-mono text-xs text-fg-subtle" >
            {task.id.substring(0, 8)}...
          </div></HoverHint>
          <div className="mt-3">
            <TaskCostDetail taskId={task.id} status={task.status} />
          </div>
        </div>
      </div>
    </div>
  );
}
