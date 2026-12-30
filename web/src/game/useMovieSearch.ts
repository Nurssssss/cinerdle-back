import { useEffect, useMemo, useState } from "react";
import { api, errorText, isUnauthorized } from "../api/http";
import type { Movie } from "../api/types";
import { searchCatalog } from "./catalog";
import { MIN_QUERY, SEARCH_DEBOUNCE_MS } from "../config";
import { useClient } from "./context";

export type SearchState =
  | { status: "idle" | "loading"; movies: [] }
  | { status: "ready"; movies: Movie[] }
  | { status: "error"; movies: []; message: string };

type Settled = { key: string; state: SearchState };

/**
 * Известные фильмы находятся сразу, прямо в браузере. Сервер с задержкой дополняет их
 * редкими, порядок уже показанных не меняется. Устаревший запрос отменяется.
 */
export function useMovieSearch(text: string): { state: SearchState; retry: () => void } {
  const client = useClient();
  const query = text.trim();
  const [attempt, setAttempt] = useState(0);
  const [settled, setSettled] = useState<Settled | null>(null);
  const key = `${attempt}:${query}`;
  const enough = [...query].length >= MIN_QUERY;

  useEffect(() => {
    if (!enough) return;
    const controller = new AbortController();
    const timer = setTimeout(async () => {
      try {
        const movies = await api.searchMovies(query, controller.signal);
        if (!controller.signal.aborted) setSettled({ key, state: { status: "ready", movies } });
      } catch (error) {
        if (controller.signal.aborted) return;
        if (isUnauthorized(error)) client.sessionLost();
        setSettled({ key, state: { status: "error", movies: [], message: errorText(error) } });
      }
    }, SEARCH_DEBOUNCE_MS);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [client, enough, key, query]);

  const local = useMemo(() => (enough ? searchCatalog(query) : []), [enough, query]);
  let state: SearchState = { status: "idle", movies: [] };
  if (enough) state = settled?.key === key ? settled.state : { status: "loading", movies: [] };
  if (local.length > 0) {
    const known = new Set(local.map(({ id }) => id));
    state = {
      status: "ready",
      movies: [...local, ...state.movies.filter(({ id }) => !known.has(id))],
    };
  }
  return { state, retry: () => setAttempt((n) => n + 1) };
}
