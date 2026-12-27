'use client';
import { useText } from '@/i18n/useText';
import { translateUI } from '@/i18n/text';


import * as React from 'react';
import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { X } from 'lucide-react';
import { mainNavItems, sidebarNavConfig, isNavItemActive, getSectionFromPath } from '@/config/navigation';
import { getRuntimeBackendFlavor } from '@/lib/runtime-config';
import { useAuth } from '@/components/providers/AuthProvider';

interface MobileNavProps {
  currentSection: string;
  onClose: () => void;
  tools?: React.ReactNode;
}

/**
 * MobileNav provides a full-screen navigation drawer for mobile devices.
 */
export function MobileNav({ currentSection, onClose, tools }: MobileNavProps) {
  const t = useText();
  const pathname = usePathname();
  const { isPlatformAdmin } = useAuth();
  const section = getSectionFromPath(pathname);
  const isSaaS = getRuntimeBackendFlavor() === 'cuttlefish';
  const isAdmin = isPlatformAdmin();
  const visibleMainNavItems = mainNavItems.filter((item) =>
    (!item.saasOnly || isSaaS) && (!item.selfHostedOnly || !isSaaS) && (!item.platformAdminOnly || isAdmin)
  );
  const sidebarItems = (sidebarNavConfig[section] || []).filter((item) =>
    (!item.saasOnly || isSaaS) &&
    (!item.selfHostedOnly || !isSaaS) &&
    (!item.platformAdminOnly || isAdmin)
  );

  return (
    <div className="fixed inset-0 z-50 flex flex-col bg-[var(--yj-panel-bg)]">
      {/* Header */}
      <div className="yj-mobile-actions flex shrink-0 items-center gap-3 h-12 px-4 border-b border-border">
        <span className="mr-auto font-semibold text-fg-default">{t("common.navigationc7ed24")}</span>
        {tools}
        <button
          onClick={onClose}
          className="p-2 rounded-md hover:bg-canvas-subtle"
          aria-label={t("common.closeNavigation3b2508")}
        >
          <X className="w-5 h-5" />
        </button>
      </div>

      {/* Navigation content */}
      <div className="min-h-0 flex-1 overflow-y-auto">
        {/* Main navigation */}
        <nav className="p-4 border-b border-border">
          <p className="text-xs text-fg-muted mb-2 uppercase tracking-wider">{t("common.mainNavigationfb1c7d")}</p>
          <ul className="space-y-1">
            {visibleMainNavItems.map((item) => {
              const isActive = isNavItemActive(item.href, pathname);
              const Icon = item.icon;

              return (
                <li key={item.href}>
                  <Link
                    href={item.href}
                    onClick={onClose}
                    className={`
                      flex items-center gap-3 px-3 py-2.5 rounded-md text-sm
                      transition-colors duration-fast
                      ${
                        isActive
                          ? 'bg-accent-subtle text-accent-fg font-medium'
                          : 'text-fg-muted hover:text-fg-default hover:bg-canvas-subtle'
                      }
                    `}
                    aria-current={isActive ? 'page' : undefined}
                  >
                    {Icon && <Icon className="w-5 h-5" />}
                    {translateUI(item.label, t)}
                  </Link>
                </li>
              );
            })}
          </ul>
        </nav>

        {/* Section navigation */}
        <nav className="p-4">
          <p className="text-xs text-fg-muted mb-2 uppercase tracking-wider">
            {t(visibleMainNavItems.find((item) => item.href.includes(section))?.label || "common.sectionNavigation3bc255")}
          </p>
          <ul className="space-y-1">
            {sidebarItems.map((item) => {
              const isActive = isNavItemActive(item.href, pathname);
              const Icon = item.icon;

              return (
                <li key={item.href}>
                  <Link
                    href={item.href}
                    onClick={onClose}
                    className={`
                      flex items-center gap-3 px-3 py-2.5 rounded-md text-sm
                      transition-colors duration-fast
                      ${
                        isActive
                          ? 'bg-accent-subtle text-accent-fg font-medium'
                          : 'text-fg-muted hover:text-fg-default hover:bg-canvas-subtle'
                      }
                    `}
                    aria-current={isActive ? 'page' : undefined}
                  >
                    {Icon && <Icon className="w-5 h-5" />}
                    {translateUI(item.label, t)}
                  </Link>
                </li>
              );
            })}
          </ul>
        </nav>
      </div>
    </div>
  );
}
