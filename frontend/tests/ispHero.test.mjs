import assert from "node:assert/strict";
import test from "node:test";
import { heroMovies } from "../src/lib/ispHero.ts";

const local = [{id: 2, title: "Alpha", year: 2025}, {id: 1, title: "Beta"}];
const recent = {id: 3, title: "Gamma", href: "/movie/1600000006", year: 2026,
  trailer: "abcdefghijk", banner: "https://image.tmdb.org/banner", logo: "https://image.tmdb.org/logo"};

test("keeps the first local slide and uses the server's selected ISP version", () => {
  const slides = heroMovies(local, [recent, recent], 3);
  assert.equal(slides[0], local[0]);
  assert.deepEqual(slides.map(m => m.id), [2, 1600000006, 1]);
  assert.equal(slides[1].isp, recent);
  assert.equal(slides[1].logo_path, recent.logo);
  assert.equal(slides[1].tmdb_backdrop_url, recent.banner);
  assert.equal(slides[1].tmdb_trailer_url, "https://www.youtube.com/watch?v=abcdefghijk");
  assert.equal(heroMovies(local, [recent], 2).length, 2);
});

test("skips duplicate, unbridged, incomplete and local-preferred titles", () => {
  for (const change of [{title:" alpha ",year:2025},{href:"/isp/1/3"},{href:"/movie/1"},
    {href:"/tv-series/1600000007"},{banner:""},{trailer:"invalid"}]) {
    assert.deepEqual(heroMovies(local, [{...recent,...change}], 10), local);
  }
  assert.deepEqual(heroMovies(local, [], 10), local);
  assert.equal(heroMovies([], [recent], 10)[0].isp, recent);
});
