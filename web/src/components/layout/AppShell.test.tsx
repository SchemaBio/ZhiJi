import * as React from 'react';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { AppShell } from './AppShell';

vi.mock('next/navigation', () => ({ usePathname: () => '/tasks' }));
vi.mock('next/link', () => ({
  default: (props: React.ComponentProps<'a'>) => <a {...props} onClick={event => {
    event.preventDefault();
    props.onClick?.(event);
  }} />,
}));
vi.mock('@/hooks/useMediaQuery', () => ({ useMediaQuery: (query: string) => query.startsWith('(max-width:') }));
vi.mock('@/lib/runtime-config', () => ({ getRuntimeBackendFlavor: () => 'cuttlefish' }));
vi.mock('@/lib/billing', () => ({ BILLING_UPDATED_EVENT: 'billing', getBillingBalance: async () => ({ balance: 25 }) }));
vi.mock('@/components/providers/AuthProvider', () => ({ useAuth: () => ({ isPlatformAdmin: () => false }) }));
vi.mock('@/components/announcements/Announcements', () => ({
  AnnouncementsProvider: ({ children }: React.PropsWithChildren) => children,
  AnnouncementButton: () => null,
  AnnouncementBanners: () => null,
}));
vi.mock('@/components/support/SupportDialog', () => ({ SupportDialog: () => null }));
vi.mock('./SidebarNav', () => ({ SidebarNav: () => null }));
vi.mock('./UploadProgressMenu', () => ({ UploadProgressMenu: () => <button>Uploads</button> }));

it('keeps uploads in the narrow header and closes navigation when opening the balance link', async () => {
  render(<AppShell><div /></AppShell>);
  const header = within(screen.getByRole('banner'));
  expect(header.getByRole('button', { name: 'Uploads' })).toBeVisible();
  expect(header.queryByRole('link', { name: /当前余额/ })).toBeNull();
  fireEvent.click(header.getByRole('button', { name: '打开菜单' }));
  const link = await screen.findByRole('link', { name: /当前余额 25/ });
  expect(link).toHaveAttribute('href', '/billing');
  fireEvent.click(link);
  expect(screen.queryByRole('button', { name: '关闭导航' })).toBeNull();
  expect(header.getByRole('button', { name: '打开菜单' })).toHaveAttribute('aria-expanded', 'false');
});
