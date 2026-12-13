type Movie = { id: string; title: string; year?: number; tmdb?: number };

// Resolve duplicates in library priority order before rotating the sources.
export function movieSlides<T extends Movie>(sources: T[][], limit = 9): T[] {
  const routes = new Set<string>();
  const releases = new Set<string>();
  const matches = new Set<number>();
  const queues = sources.map(source => source.filter(movie => {
    const release = movie.title.trim().toLowerCase() + "|" + (movie.year || "");
    if (routes.has(movie.id) || releases.has(release) || (movie.tmdb && matches.has(movie.tmdb))) return false;
    routes.add(movie.id);
    releases.add(release);
    if (movie.tmdb) matches.add(movie.tmdb);
    return true;
  }));
  const slides: T[] = [];
  for (let i = 0; slides.length < limit && queues.some(q => i < q.length); i++) {
    for (const queue of queues) {
      if (queue[i] && slides.length < limit) slides.push(queue[i]);
    }
  }
  return slides;
}
