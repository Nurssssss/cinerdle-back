// Типы контракта docs/API.md. Менять только вместе с ним.
export type User = {
  id: string;
  nickname: string;
  is_guest: boolean;
  email: string | null;
  wins: number;
  losses: number;
  rating: number;
  created_at: string;
};
export type Movie = {
  id: number;
  title: string;
  original_title: string;
  year: number | null;
  poster_path: string | null;
};
export type Role = "actor" | "director" | "composer";
export type Person = { id: number; name: string; role: Role; profile_path: string | null };
export type Player = {
  id: string;
  nickname: string;
  rating: number;
  hints_left: number;
  time_left: number;
  skips_left: number;
  blocks_left: number;
  connected: boolean;
};
/** uses: сколько раз человек уже был связью. В примере на главной его нет. */
export type Link = Person & { uses?: number };
export type ChainItem = { movie: Movie; player_id: string | null; links: Link[] };
export type Hint = { movie_id: number; persons: Person[] };
export type Game = {
  session_id: string;
  players: [Player, Player];
  current_turn_user_id: string;
  /** Отсчёт перед первым ходом. 0: игра идёт. */
  starts_in_ms: number;
  turn_remaining_ms: number;
  turn_duration_ms: number;
  /** Сколько раз за партию фильмы может связать один человек. */
  link_limit: number;
  chain: ChainItem[];
  /** Фильм получателя сейчас проверяется. */
  move_checking: boolean;
  /** Своя подсказка к текущему фильму, иначе null. */
  hint: Hint | null;
  /** Кто закрыт блоком в текущем ходе. */
  blocked: Person | null;
  /** Сколько получатель ещё может поставить блок. 0: нельзя. */
  block_remaining_ms: number;
  /** Сколько раз ещё можно ненадолго уйти со страницы. Только про получателя. */
  page_warnings_left: 0 | 1;
  /** Сколько осталось, чтобы вернуться на страницу. null: получатель на ней. */
  page_return_in_ms: number | null;
};

export type Invite = { code: string; expires_in_ms: number };
/** Кто зовёт сыграть. online: создатель сейчас на связи. */
export type InviteInfo = { nickname: string; online: boolean };

export type ClientMessage =
  | {
      type:
        | "find_match"
        | "cancel_search"
        | "skip_turn"
        | "request_hint"
        | "use_time"
        | "use_block"
        | "leave_game"
        | "create_invite"
        | "cancel_invite";
    }
  | { type: "page_state"; payload: { visible: boolean } }
  | { type: "join_invite"; payload: { code: string } }
  | { type: "make_move"; payload: { movie_id: number } };

export type RejectReason =
  | "not_connected"
  | "already_used"
  | "links_used_up"
  | "blocked"
  | "movie_not_found"
  | "check_failed";
export type EndReason = "timeout" | "surrender" | "left_page" | "cancelled";
export type RatingUpdate = { player_id: string; before: number; after: number };
export type GameResult = {
  winner_id: string | null;
  reason: EndReason;
  game: Game;
  /** null: рейтинг не менялся. */
  ratings: RatingUpdate[] | null;
};
export type WsErrorCode =
  | "not_your_turn"
  | "no_game"
  | "no_skips"
  | "no_hints"
  | "no_time"
  | "no_blocks"
  | "block_unavailable"
  | "already_in_game"
  | "bad_message"
  | "rate_limited"
  | "invite_not_found"
  | "invite_busy"
  | "invite_away"
  | "own_invite";

export type ServerMessage =
  | {
      type: "hello";
      payload: {
        user: User;
        searching: boolean;
        game: Game | null;
        last_result: GameResult | null;
        invite: Invite | null;
      };
    }
  | { type: "search_started"; payload: object }
  | { type: "search_cancelled"; payload: object }
  | { type: "invite_created"; payload: { invite: Invite } }
  | { type: "invite_cancelled"; payload: { reason: "cancelled" | "expired" } }
  | { type: "game_started"; payload: { game: Game } }
  | { type: "turn_update"; payload: { game: Game; event: "move" | "skip" | "time" | "block" } }
  | {
      type: "move_rejected";
      payload: { reason: RejectReason; movie: Movie | null; message: string };
    }
  | { type: "hint_revealed"; payload: Hint & { hints_left: number } }
  | { type: "page_warning"; payload: { warnings_left: 0 } }
  | { type: "player_status"; payload: { player_id: string; connected: boolean } }
  | { type: "game_ended"; payload: GameResult }
  | { type: "error"; payload: { code: WsErrorCode; message: string } };
