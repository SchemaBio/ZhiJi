'use client';

import * as React from 'react';
import { useText } from '@/i18n/useText';

export function OmittedOutputs({ missing }: { missing?: string[] }) {
  const t = useText();
  if (!missing?.length) return null;

  // The local catalog lists filenames. Preserve them exactly, including prefixes like "mt".
  return (
    <details className="mt-3 rounded-lg border border-amber-200 bg-amber-50 p-3 text-xs text-amber-900 dark:border-amber-800 dark:bg-amber-950 dark:text-amber-100">
      <summary className="cursor-pointer font-medium">{t('downloadDisplay.omitted', { count: missing.length })}</summary>
      <ul className="mt-2 list-disc space-y-1 pl-4 leading-5 [overflow-wrap:anywhere]">
        {missing.map((item, index) => <li key={index}>{item}</li>)}
      </ul>
    </details>
  );
}
