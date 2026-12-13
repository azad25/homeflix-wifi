import assert from "node:assert/strict";
import test from "node:test";
import { movieSlides } from "../src/lib/movieSlides.ts";

const movie = (id,title,tmdb,year=2026) => ({ id, title, tmdb, year });
const a = movie("/movie/1", "Moon", 7);
const b = movie("/movie/1600000002", "River", 8);
const c = movie("/tmdb-movie/9", "Cloud", 9);

test("Movies hero alternates sources and favors playable releases", () => {
  const remake = movie("/movie/2","Moon",10,2009);
  const slides = movieSlides([[a,remake],[movie("x"," MOON "),b],[movie("y","Translated",8),c]]);
  assert.deepEqual(slides,[a,b,c,remake]);
});
test("Missing sources, route aliases and slide limits", () => {
  assert.deepEqual(movieSlides([[], [b], [c]],1), [b]);
  assert.deepEqual(movieSlides([[a], [movie(a.id,"Alternate")], []]), [a]);
  assert.deepEqual(movieSlides([[],[],[c]]),[c]);
  assert.deepEqual(movieSlides([[],[],[]]),[]);
});
