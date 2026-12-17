// Privacy guard: no anonymous usage reports from `next build` to Vercel.
// Set here rather than in package.json, so updates don't reinstall packages.
// (next build reads this file before it starts its telemetry.)
process.env.NEXT_TELEMETRY_DISABLED = process.env.NEXT_TELEMETRY_DISABLED || '1';

/** @type {import('next').NextConfig} */
const nextConfig = {
  output: 'standalone',
  // The auto-updater builds into a side folder (HOMEFLIX_NEXT_DIST=.next-build)
  // while the running site keeps serving .next, then swaps the folders.
  distDir: process.env.HOMEFLIX_NEXT_DIST || '.next',
  
  // Performance optimizations
  experimental: {
    optimizePackageImports: ['framer-motion', 'lucide-react', '@radix-ui/react-select'],
  },

  // Development configuration
  allowedDevOrigins: ['192.168.0.109', 'localhost', '127.0.0.1', '0.0.0.0'],

  // Compiler optimizations
  compiler: {
    removeConsole: process.env.NODE_ENV === 'production',
  },

  // Bundle optimization
  webpack: (config, { dev, isServer }) => {
    // Optimize bundle splitting
    if (!dev && !isServer) {
      config.optimization.splitChunks = {
        chunks: 'all',
        cacheGroups: {
          vendor: {
            test: /[\\/]node_modules[\\/]/,
            name: 'vendors',
            chunks: 'all',
          },
          common: {
            name: 'common',
            minChunks: 2,
            chunks: 'all',
            enforce: true,
          },
        },
      };
    }

    // Optimize imports
    config.resolve.alias = {
      ...config.resolve.alias,
      '@': require('path').resolve(__dirname, 'src'),
    };

    return config;
  },

  // Static optimization
  trailingSlash: false,
  poweredByHeader: false,
  
  eslint: {
    ignoreDuringBuilds: true,
  },

  // Image optimization
  images: {
    formats: ['image/webp', 'image/avif'],
    minimumCacheTTL: 31536000, // 1 year
    dangerouslyAllowSVG: true,
    contentSecurityPolicy: "default-src 'self'; script-src 'none'; sandbox;",
    remotePatterns: [
      {
        protocol: 'http',
        hostname: 'localhost',
        port: '8252',
        pathname: '/api/**',
      },
      {
        protocol: 'http',
        hostname: '172.20.0.1',
        port: '8252',
        pathname: '/api/**',
      },
      {
        protocol: 'http',
        hostname: '**',
        port: '8252',
        pathname: '/api/**',
      },
      {
        protocol: 'https',
        hostname: 'homeflix.ferdousazad.com',
        pathname: '/api/**',
      },
      {
        protocol: 'https',
        hostname: 'image.tmdb.org',
        pathname: '/t/p/**',
      },
    ],
    domains: ['localhost', '172.20.0.1', 'image.tmdb.org', 'homeflix.ferdousazad.com'],
  },

  // Headers for caching
  async headers() {
    return [
      {
        source: '/(.*)',
        headers: [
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
          // Privacy guard: send only the site name (never full page paths) to
          // other sites. Not "no-referrer": YouTube refuses to play embeds
          // that arrive without one (error 153).
          {
            key: 'Referrer-Policy',
            value: 'strict-origin-when-cross-origin',
          },
          // Turn off browser features HomeFlix never uses, including the
          // ad-interest APIs (FLoC / Topics).
          {
            key: 'Permissions-Policy',
            value: 'camera=(), microphone=(), geolocation=(), payment=(), usb=(), browsing-topics=()',
          },
        ],
      },
      {
        source: '/api/(.*)',
        headers: [
          {
            key: 'Cache-Control',
            value: 'public, s-maxage=60, stale-while-revalidate=300',
          },
        ],
      },
      {
        source: '/api/pin/:path*',
        headers: [{ key: 'Cache-Control', value: 'private, no-store' }],
      },
      {
        source: '/api/admin/external/:path*',
        headers: [{ key: 'Cache-Control', value: 'private, no-store' }],
      },
      {
        source: '/api/isp/:path*',
        headers: [{ key: 'Cache-Control', value: 'private, no-store' }],
      },
      {
        source: '/_next/static/(.*)',
        headers: [
          {
            key: 'Cache-Control',
            value: 'public, max-age=31536000, immutable',
          },
        ],
      },
    ];
  },

  async rewrites() {
    return [
      {
        source: '/api/admin/external/:path*',
        destination: 'http://127.0.0.1:8252/api/admin/external/:path*',
      },
      {
        source: '/api/isp/:path*',
        destination: 'http://127.0.0.1:8252/api/isp/:path*',
      },
      {
        source: '/api/:path*',
        destination: 'http://localhost:8252/api/:path*',
      },
    ];
  },

  env: {
    NEXT_PUBLIC_API_URL: process.env.NEXT_PUBLIC_API_URL || (
      process.env.NODE_ENV === 'production' 
        ? 'http://172.20.0.1:8252' 
        : 'http://localhost:8252'
    ),
  },
};

module.exports = nextConfig;
