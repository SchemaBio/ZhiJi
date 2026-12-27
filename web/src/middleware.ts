import { demoContentSecurityPolicy, isDemoPath, isDemoWorkerPath } from './lib/demo/policy';
import { checkTaskDetailAccess } from './lib/task-detail-access';
import { contentSecurityPolicy, isDuckDBWorkerPath } from './lib/content-security-policy';
import { NextResponse, type NextRequest } from 'next/server';
import { localeCookie, resolveLocale } from './i18n/locales';
import { createTextTranslator } from './i18n/text';

function createNonce() {
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  return btoa(String.fromCharCode(...Array.from(bytes)));
}

export async function middleware(request: NextRequest) {
  const nonce = createNonce();
  const demo = isDemoPath(request.nextUrl.pathname);
  const demoWorker = isDemoWorkerPath(request.nextUrl.pathname);
  let csp = contentSecurityPolicy(nonce, isDuckDBWorkerPath(request.nextUrl.pathname));
  if (demo || demoWorker) {
    // Next's request URL can contain the internal bind address behind a proxy.
    // Resolve the browser origin only for the isolated Demo policy.
    const internalOrigin = new URL(request.url);
    const forwardedProtocol = request.headers.get('x-forwarded-proto');
    const protocol = forwardedProtocol === 'https' || forwardedProtocol === 'http' ? forwardedProtocol + ':' : internalOrigin.protocol;
    const publicOrigin = new URL(`${protocol}//${request.headers.get('host') ?? internalOrigin.host}`);
    csp = demoContentSecurityPolicy(nonce, publicOrigin.origin, demoWorker);
  }
  const requestHeaders = new Headers(request.headers);
  // Always overwrite client-supplied markers; they cannot bypass business auth.
  requestHeaders.set('x-zhiji-public-demo', demo ? '1' : '0');
  requestHeaders.set('x-zhiji-demo-locale', demo ? request.nextUrl.searchParams.get('lang') ?? '' : '');
  requestHeaders.set('x-nonce', nonce);
  requestHeaders.set('Content-Security-Policy', csp);

  const taskRoute = request.nextUrl.pathname.match(/^\/tasks\/([0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12})\/?$/i);
  if (taskRoute) {
    const token = request.cookies.get('access_token')?.value;
    const access = token ? await checkTaskDetailAccess(taskRoute[1], token) : 'unauthorized';
    if (access === 'not_found') {
      const destination = request.nextUrl.clone();
      destination.pathname = '/404'; destination.search = '';
      const response = NextResponse.rewrite(destination, { status: 404, request: { headers: requestHeaders } });
      response.headers.set('Content-Security-Policy', csp);
      response.headers.set('Cache-Control', 'private, no-store');
      return response;
    }
    if (access === 'unauthorized') {
      return NextResponse.redirect(new URL('/login', request.url));
    }
    if (access === 'unavailable') {
      const locale = resolveLocale(request.cookies.get(localeCookie)?.value, process.env.ZHIJI_DEFAULT_LOCALE ?? process.env.NEXT_PUBLIC_DEFAULT_LOCALE);
      return new NextResponse(createTextTranslator(locale)('display.taskServiceTemporarilyUnavailableTryAgainLater3eff7e'), { status: 503, headers: { 'Content-Type': 'text/plain; charset=utf-8', 'Content-Language': locale, 'Cache-Control': 'private, no-store' } });
    }
  }

  const response = NextResponse.next({
    request: {
      headers: requestHeaders,
    },
  });
  response.headers.set('Content-Security-Policy', csp);
  if (/^\/duckdb\/1\.32\.0-csp2\/(duckdb-(eh|mvp)\.wasm|duckdb-browser-(eh|mvp)\.worker\.js)$/.test(request.nextUrl.pathname)) {
    response.headers.set('Cache-Control', 'public, max-age=31536000, immutable');
  }
  return response;
}

export const config = {
  matcher: ['/((?!api|_next/static|_next/image|favicon.ico).*)'],
};
