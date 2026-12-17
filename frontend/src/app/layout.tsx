import type { Metadata } from "next";
import "./globals.css";
import { EnhancedAudioProvider } from "@/contexts/EnhancedAudioContext";
import { NavigationLoaderProvider } from "@/contexts/NavigationLoaderContext";
import { MusicPlayerProvider } from "@/contexts/MusicPlayerContext";
import { DialogProvider } from "@/components/providers/DialogProvider";
import NavigationLoader from "@/components/NavigationLoader";
import SWRProvider from "@/components/providers/SWRProvider";
import WidgetPreloader from "@/components/WidgetPreloader";
import { Suspense } from "react";
import { PRIVACY_BOOT_SCRIPT } from "@/lib/privacy";

export const metadata: Metadata = {
  title: {
    template: "%s | HomeFlix",
    default: "HomeFlix - Your Personal Streaming Platform"
  },
  description: "Your personal Netflix-style streaming platform",
  keywords: ["streaming", "movies", "tv shows", "entertainment", "homeflix"],
  authors: [{ name: "HomeFlix Team" }],
  creator: "HomeFlix",
  publisher: "HomeFlix",
  formatDetection: {
    email: false,
    address: false,
    telephone: false,
  },
  icons: {
    icon: [
      { url: '/favicon.ico', sizes: 'any' },
      { url: '/icon.svg', type: 'image/svg+xml' },
      { url: '/favicon-16x16.png', type: 'image/png', sizes: '16x16' },
      { url: '/favicon-32x32.png', type: 'image/png', sizes: '32x32' }
    ],
    apple: [
      { url: '/apple-touch-icon.png', sizes: '180x180', type: 'image/png' }
    ],
  },
  manifest: '/site.webmanifest',
};

export const viewport = {
  width: 'device-width',
  initialScale: 1,
  maximumScale: 1,
  themeColor: '#000000',
};

export default function RootLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return (
    <html lang="en" className="dark">
      <head>
        {/* Privacy guard (docs/PRIVACY_GUARD.md): first, so TMDB pictures go
            through the server's cache before anything asks for one when that
            switch is on. With it off, the script adds the usual preconnect to
            image.tmdb.org instead. */}
        <script dangerouslySetInnerHTML={{ __html: PRIVACY_BOOT_SCRIPT }} />
        {/* Trailers: warm YouTube's player + thumbnail hosts. */}
        <link rel="preconnect" href="https://www.youtube.com" />
        <link rel="preconnect" href="https://www.youtube-nocookie.com" />
        <link rel="preconnect" href="https://i.ytimg.com" />
        {/* Self-hosted Inter font preloaded - no external URL */}
        <link rel="preload" href="/fonts/Inter/InterVariable.woff2" as="font" type="font/woff2" crossOrigin="anonymous" />

        {/* Performance hints */}
        <meta name="color-scheme" content="dark" />

        {/* Prevent FOUC */}
        <script
          dangerouslySetInnerHTML={{
            __html: `
              (function() {
                try {
                  var theme = localStorage.getItem('theme') || 'dark';
                  document.documentElement.classList.add(theme);
                } catch (e) {}
              })();
            `,
          }}
        />
      </head>
      <body className="text-white antialiased" style={{ fontFamily: 'var(--tv-font)', backgroundColor: '#000' }}>
        <DialogProvider>
          <SWRProvider>
            <NavigationLoaderProvider>
              <EnhancedAudioProvider>
                <MusicPlayerProvider>
                  <Suspense fallback={<div className="min-h-screen bg-black" />}>
                    <WidgetPreloader />
                    <NavigationLoader />
                    {children}
                  </Suspense>
                </MusicPlayerProvider>
              </EnhancedAudioProvider>
            </NavigationLoaderProvider>
          </SWRProvider>
        </DialogProvider>
      </body>
    </html>
  );
}
