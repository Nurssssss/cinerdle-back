// Выдуманные данные только для тестов.
import type { ChainItem, Game, Movie, User } from "../api/types";

export const movie = (id: number, extra: Partial<Movie> = {}): Movie => ({
  id,
  title: `Фильм ${id}`,
  original_title: `Movie ${id}`,
  year: 2000 + id,
  poster_path: null,
  ...extra,
});

export const user = (extra: Partial<User> = {}): User => ({
  id: "me",
  nickname: "Я",
  is_guest: true,
  email: null,
  wins: 0,
  losses: 0,
  rating: 1000,
  created_at: "2026-12-30T00:00:00Z",
  ...extra,
});

const start: ChainItem = { movie: movie(1), player_id: null, links: [] };

const help = { hints_left: 2, time_left: 1, skips_left: 1, blocks_left: 1 };

export const game = (extra: Partial<Game> = {}): Game => ({
  session_id: "g1",
  players: [
    { id: "me", nickname: "Я", rating: 1000, ...help, connected: true },
    { id: "rival", nickname: "Соперник", rating: 1040, ...help, connected: true },
  ],
  current_turn_user_id: "me",
  starts_in_ms: 0,
  turn_remaining_ms: 30_000,
  turn_duration_ms: 30_000,
  link_limit: 4,
  chain: [start],
  move_checking: false,
  hint: null,
  blocked: null,
  block_remaining_ms: 0,
  page_warnings_left: 1,
  page_return_in_ms: null,
  ...extra,
});

export const move = (id: number, player_id: string): ChainItem => ({
  movie: movie(id),
  player_id,
  links: [{ id: 7, name: "Общий Актёр", role: "actor", profile_path: null, uses: 1 }],
});
