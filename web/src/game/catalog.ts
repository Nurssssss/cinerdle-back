import type { Movie } from "../api/types";

type Row = [id: number, title: string, original: string, year: number, poster: string];
type Entry = { movie: Movie; names: string[] };

const LIMIT = 10;
const RETRY_MS = [1_000, 3_000, 10_000, 30_000, 60_000, 120_000];

/** Известные фильмы, от самых известных. Пусто, пока список не загрузился. */
let entries: Entry[] = [];

/** Без регистра, «ё» и знаков препинания: «человек паук» находит «Человек-паук». */
export const simplify = (text: string) =>
  text
    .toLowerCase()
    .normalize("NFD")
    .replace(/\p{M}/gu, "")
    .replace(/[^\p{L}\p{N}]+/gu, " ")
    .trim();

export function setCatalog(rows: Row[]) {
  entries = rows.map(([id, title, original_title, year, poster]) => ({
    movie: { id, title, original_title, year: year || null, poster_path: poster || null },
    names: [...new Set([simplify(title), simplify(original_title)])],
  }));
}

/** Загружает список в фоне. Без него поиск идёт через сервер. */
export async function loadCatalog() {
  for (const pause of RETRY_MS) {
    try {
      const response = await fetch("/api/v1/movies/catalog");
      const rows: unknown = response.ok ? await response.json() : [];
      if (Array.isArray(rows) && rows.length > 0) {
        setCatalog(rows as Row[]);
        return;
      }
    } catch {
      // Связь оборвалась: попробуем ещё раз.
    }
    await new Promise((resolve) => setTimeout(resolve, pause));
  }
}

/** Чем меньше, тем лучше. null: не подходит. */
function rank(name: string, query: string, words: string[]) {
  if (name === query) return 0;
  if (name.startsWith(`${query} `)) return 1;
  if (name.startsWith(query)) return 2;
  const padded = ` ${name}`;
  if (padded.includes(` ${query}`)) return 3;
  return words.every((word) => padded.includes(` ${word}`)) ? 4 : null;
}

export function searchCatalog(text: string): Movie[] {
  const query = simplify(text);
  if (!query) return [];
  const words = query.split(" ");
  const found: Movie[][] = [[], [], [], [], []];
  for (const { movie, names } of entries) {
    const ranks = names.map((name) => rank(name, query, words)).filter((value) => value !== null);
    if (ranks.length > 0) found[Math.min(...ranks)]!.push(movie);
  }
  return found.flat().slice(0, LIMIT);
}
