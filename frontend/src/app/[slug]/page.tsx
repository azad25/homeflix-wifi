"use client";

import { ISPHome } from "@/components/isp/ISPShelf";
import Navbar from "@/components/Navbar";
import ErrorBoundary from "@/components/ErrorBoundary";
import { BackendWidgetRenderer, WidgetManagementButton } from "@/components/widgets";
import { useParams, useRouter } from "next/navigation";
import { getApiUrl } from "@/lib/api";
import { useEffect, useState } from "react";

export default function DynamicPage() {
  const { slug } = useParams<{ slug: string }>() || { slug: "" };
  const router = useRouter();

  const [homeSlug, setHomeSlug] = useState<string>();
  useEffect(() => {
    const controller = new AbortController();
    fetch(getApiUrl() + "/api/pages/home", { signal: controller.signal })
      .then(r => r.ok ? r.json() : null).then(data => setHomeSlug(data?.slug))
      .catch(() => {});
    return () => controller.abort();
  }, []);

  // "home" is the built-in Home page, which lives at "/".
  useEffect(() => {
    if (slug === "home") router.replace("/");
  }, [slug, router]);
  if (slug === "home") return null;

  return (
    <div className="min-h-screen bg-black">
      <Navbar />
      <ErrorBoundary>
        <BackendWidgetRenderer page={slug} className="py-8 mt-12 px-3 md:px-6 lg:px-8" />
        {homeSlug === slug && <ISPHome />}
      </ErrorBoundary>
      <WidgetManagementButton page={slug} showPerformance={true} />
    </div>
  );
}
