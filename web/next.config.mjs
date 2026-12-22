/** @type {import('next').NextConfig} */
const isProduction = process.env.NODE_ENV === 'production';

const nextConfig = {
  output: 'standalone',
  reactStrictMode: true,
  // All <Image> usages render static /logo.svg; disable server-side raster
  // image optimization and exclude sharp/libvips from the standalone trace.
  images: {
    unoptimized: true,
  },
  outputFileTracingExcludes: {
    '*': [
      '**/node_modules/sharp/**/*',
      '**/node_modules/@img/**/*',
      '**/node_modules/.pnpm/sharp@*/**/*',
      '**/node_modules/.pnpm/@img+*/**/*',
    ],
    '**/*': [
      '**/node_modules/sharp/**/*',
      '**/node_modules/@img/**/*',
      '**/node_modules/.pnpm/sharp@*/**/*',
      '**/node_modules/.pnpm/@img+*/**/*',
    ],
  },

  async rewrites() {
    // Serve legacy /duckdb/* paths from the single canonical bundle under
    // /duckdb/1.32.0-csp2/. Middleware executes before these rewrites and
    // applies the exact per-path CSP headers.
    return {
      beforeFiles: [
        {
          source: '/duckdb/duckdb-eh.wasm',
          destination: '/duckdb/1.32.0-csp2/duckdb-eh.wasm',
        },
        {
          source: '/duckdb/duckdb-mvp.wasm',
          destination: '/duckdb/1.32.0-csp2/duckdb-mvp.wasm',
        },
        {
          source: '/duckdb/duckdb-browser-eh.worker.js',
          destination: '/duckdb/1.32.0-csp2/duckdb-browser-eh.worker.js',
        },
        {
          source: '/duckdb/duckdb-browser-mvp.worker.js',
          destination: '/duckdb/1.32.0-csp2/duckdb-browser-mvp.worker.js',
        },
      ],
    };
  },

  async headers() {
    return [
      {
        source: '/runtime-config.js',
        headers: [{ key: 'Cache-Control', value: 'no-store' }],
      },
      {
        source: '/:path*',
        headers: [
          ...(isProduction
            ? [
                {
                  key: 'Strict-Transport-Security',
                  value: 'max-age=63072000; includeSubDomains; preload',
                },
              ]
            : []),
          {
            key: 'X-Content-Type-Options',
            value: 'nosniff',
          },
          {
            key: 'X-Frame-Options',
            value: 'DENY',
          },
          {
            key: 'X-XSS-Protection',
            value: '1; mode=block',
          },
          {
            key: 'Referrer-Policy',
            value: 'strict-origin-when-cross-origin',
          },
          {
            key: 'Permissions-Policy',
            value: 'camera=(), microphone=(), geolocation=()',
          },
        ],
      },
    ];
  },
};

export default nextConfig;
