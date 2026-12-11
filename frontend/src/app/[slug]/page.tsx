"use client";

import Navbar from "@/components/Navbar";
import ErrorBoundary from "@/components/ErrorBoundary";
import { BackendWidgetRenderer, WidgetManagementButton } from "@/components/widgets";
import { useParams, useRouter } from "next/navigation";
import { useEffect } from "react";

export default function DynamicPage() {
  const { slug } = useParams<{ slug: string }>() || { slug: "" };
  const router = useRouter();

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
      </ErrorBoundary>
      <WidgetManagementButton page={slug} showPerformance={true} />
    </div>
  );
}
