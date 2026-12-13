"use client";

import { Suspense, useEffect, useState } from "react";
import { useSearchParams, useRouter } from "next/navigation";
import Navbar from "@/components/Navbar";
import { ISPTile, useISP } from "@/components/isp/ISPShelf";
import { ispData, ispKey, queryString, type ISPQuery } from "@/lib/ispLibrary";
import { TVGridSkeleton } from "@/components/tv/TVPage";

const control = "rounded-xl border border-white/10 bg-zinc-900 px-4 py-2.5 text-sm text-white";
function Catalog() {
  const params = useSearchParams();
  const router = useRouter();
  const [sources, setSources] = useState<{ id: number; name: string }[]>([]);
  const query: ISPQuery = params ? Object.fromEntries(params.entries()) : {};
  const page = Math.max(1, Number(query.page) || 1);
  const result = useISP(query);
  const [search, setSearch] = useState(query.q || "");
  useEffect(() => setSearch(query.q || ""), [query.q]);
  useEffect(() => { ispData<typeof sources>("sources").then(setSources).catch(() => {}); }, []);
  function change(update: ISPQuery) {
    router.push("/isp?" + queryString({ ...query, page: "1", ...update }));
  }
  return <main className="tv-gutter min-h-screen bg-black pb-24 pt-28 text-white">
    <h1 className="mb-4 text-4xl font-bold tracking-tight">Streaming Library</h1>
    <form className="mb-7 flex flex-wrap gap-2" onSubmit={e => {e.preventDefault(); change({ q: search.trim() });}}>
      <input aria-label="Search streaming library" type="search" className={control+" min-w-0 flex-1 basis-60"} placeholder="Title, cast or director" value={search} onChange={e => setSearch(e.target.value)} />
      <button className="tv-btn tv-btn-primary">Search</button>
      <select className={control} aria-label="Type" value={query.kind || ""} onChange={e => change({kind:e.target.value})}>
        <option value="">All titles</option><option value="movie">Movies</option><option value="tv">TV shows</option>
      </select>
      <select className={control} aria-label="Provider" value={query.source || ""} onChange={e => change({source:e.target.value})}>
        <option value="">All servers</option>{sources.map(s => <option key={s.id} value={s.id}>{s.name}</option>)}
      </select>
      <select className={control} aria-label="Collection" value={query.surface || ""} onChange={e => change({surface:e.target.value})}>
        <option value="">Full library</option><option value="home">Recently added</option><option value="latest">Latest releases</option><option value="episodes">New episodes</option><option value="saved">My List</option>
        <option value="continue">Continue Watching</option><option value="recommended">Top rated</option>
        {query.surface==="search" && <option value="search">Search results</option>}
      </select>
      <select className={control} aria-label="Sort" value={query.sort || ""} onChange={e=>change({sort:e.target.value})}>
        <option value="">Default order</option><option value="title">Title A–Z</option><option value="year">Newest year</option><option value="rating">Rating</option>
      </select>
      <a href="/isp" className={control}>Clear filters</a>
    </form>
    <div className="mb-5 flex flex-wrap gap-2">
      {(["genre","actor","director","language","year","rating"] as const).map(k => query[k] && <button key={k} className={control} onClick={()=>change({[k]:""})}>{query[k]} ×</button>)}
    </div>
    {!result ? <TVGridSkeleton count={12}/> : result.failed ? <p role="alert">The ISP catalog is unavailable. <a className="underline" href="/browse">Browse local media</a></p> :
      !result.data?.items.length ? <p>No ISP titles here yet. Check your filters or the server’s visibility in Storage.</p> :
      <div className="grid grid-cols-2 gap-x-4 gap-y-8 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 xl:grid-cols-8">
        {result.data.items.map(i => <ISPTile key={ispKey(i)} item={i} grid resume={query.surface==="continue" || query.surface==="episodes"}/>)}
      </div>}
    <div className="mt-10 flex items-center justify-center gap-5">
      <button className={control+" disabled:opacity-40"} disabled={page<=1} onClick={()=>change({page:String(page-1)})}>Previous</button>
      Page {page}
      <button className={control+" disabled:opacity-40"} disabled={!result?.data?.more} onClick={()=>change({page:String(page+1)})}>Next</button>
    </div>
  </main>;
}
export default function ISPLibrary(){
  return <><Navbar/><Suspense fallback={null}><Catalog/></Suspense></>;
}
