import type {
  EndReason,
  Game,
  GameResult,
  Invite,
  Movie,
  Player,
  RejectReason,
  ServerMessage,
  User,
  WsErrorCode,
} from "../api/types";

export type Connection = "off" | "connecting" | "online" | "lost" | "replaced";
export type Pending =
  | { type: "move"; movie: Movie }
  | { type: "skip" }
  | { type: "hint" }
  | { type: "time" }
  | { type: "block" }
  | { type: "surrender" };
/** Помощь, которая не заканчивает ход: пока она в пути, можно искать и называть фильм. */
export const isLight = ({ type }: Pending) => type === "hint" || type === "time" || type === "block";
export type Rejection = { id: number; reason: RejectReason; message: string; movie: Movie | null };

export type Searching = {
  name: "searching";
  since: number;
  /** Сервер подтвердил, что мы в очереди. */
  confirmed: boolean;
  cancelling: boolean;
};
export type Playing = {
  name: "playing";
  game: Game;
  /** Когда кончится отсчёт перед первым ходом. */
  startsAt: number;
  /** Момент по performance.now, когда ход истечёт. Решение всё равно за сервером. */
  deadline: number;
  /** До какого момента мне можно поставить блок. */
  blockUntil: number;
  /** Блок опоздал: соперник уже отправил фильм. Блок не потрачен. */
  blockLate: boolean;
  /** В этом ходу взяли «+15 секунд». at: когда мы об этом узнали. */
  bonus: { at: number } | null;
  rejection: Rejection | null;
};
export type Ended = {
  name: "ended";
  /** unknown: игра исчезла, а итога сервер не прислал, например после перезапуска. */
  outcome: "win" | "loss" | "none" | "unknown";
  reason: EndReason | "unknown";
  game: Game;
  /** Мой рейтинг до и после. null: не менялся или неизвестен. */
  rating: { before: number; after: number } | null;
};
export type Phase = { name: "idle" } | Searching | Playing | Ended;

/** Своя ссылка для друга. Живёт рядом с phase: ждать друга можно и глядя на итог прошлой игры. */
export type OwnInvite =
  | { status: "creating" | "expired"; code: null }
  | { status: "open" | "cancelling"; code: string };
/** Вход по чужой ссылке. error null: ждём ответ. */
export type Join = { code: string; error: WsErrorCode | null };

/** startFailed: игра не началась. Живёт, пока новый поиск не пойдёт на самом деле. */
export type Notice = { id: number; text: string; startFailed?: boolean };

export type State = {
  auth: "loading" | "error" | "ready";
  user: User | null;
  connection: Connection;
  phase: Phase;
  pending: Pending | null;
  notice: Notice | null;
  invite: OwnInvite | null;
  join: Join | null;
  /** Итоги, которые человек уже видел: сервер изредка присылает их повторно. */
  shownResults: readonly string[];
  /** Сколько игр должно быть в счёте после последнего итога. null: счёт свежий. */
  awaitedGames: number | null;
};

export type Action =
  | { type: "auth_loading" }
  | { type: "auth_failed" }
  | { type: "signed_in"; user: User }
  | { type: "signed_out"; notice?: string }
  | { type: "user_updated"; user: User }
  | { type: "stats_gave_up" }
  | { type: "connection"; status: "connecting" | "lost" | "replaced" }
  | { type: "search_requested"; now: number }
  | { type: "cancel_requested"; sent: boolean }
  | { type: "invite_requested" }
  | { type: "invite_cancel_requested" }
  | { type: "join_requested"; code: string }
  | { type: "join_forgotten" }
  | { type: "sent"; pending: Pending }
  | { type: "notice"; text: string }
  | { type: "notice_closed" }
  | { type: "server"; message: ServerMessage; now: number };

export const initialState: State = {
  auth: "loading",
  user: null,
  connection: "off",
  phase: { name: "idle" },
  pending: null,
  notice: null,
  invite: null,
  join: null,
  shownResults: [],
  awaitedGames: null,
};

const IDLE: Phase = { name: "idle" };

const ERROR_TEXTS: Record<WsErrorCode, string> = {
  not_your_turn: "Сейчас ходит соперник.",
  no_game: "Этой игры уже нет.",
  no_skips: "Пропусков больше нет.",
  no_hints: "Подсказок больше нет.",
  no_time: "«+15 секунд» больше нет.",
  no_blocks: "Блоков больше нет.",
  block_unavailable: "Блок не поставить: прошло 10 секунд или соперник уже назвал фильм.",
  already_in_game: "Вы уже в игре. Возвращаем вас в неё.",
  bad_message: "Сервер не понял запрос. Обновите страницу.",
  rate_limited: "Слишком много запросов. Подождите пару секунд.",
  invite_not_found: "Ссылка больше не действует.",
  invite_busy: "По ссылке уже кто-то входит.",
  invite_away: "Тот, кто вас позвал, сейчас без связи.",
  own_invite: "Это ваша ссылка.",
};

/** О каком действии этот отказ. Остальное, что ещё ждёт ответа, он не отменяет. */
const ERROR_ABOUT: Partial<Record<WsErrorCode, Pending["type"]>> = {
  no_skips: "skip",
  no_hints: "hint",
  no_time: "time",
  no_blocks: "block",
  block_unavailable: "block",
};

const withNotice = (state: State, text: string): State => ({
  ...state,
  notice: { id: (state.notice?.id ?? 0) + 1, text },
});
const withoutStartFailure = (state: State): State =>
  state.notice?.startFailed ? { ...state, notice: null } : state;

const gamesOf = (user: User) => user.wins + user.losses;
function withUser(state: State, user: User): State {
  const fresh =
    state.user?.id !== user.id ||
    (state.awaitedGames !== null && gamesOf(user) >= state.awaitedGames);
  // Старый счёт приходит и со старым рейтингом, а новый мы уже знаем из итога.
  const stale = !fresh && state.awaitedGames !== null;
  return {
    ...state,
    user: stale ? { ...user, rating: state.user!.rating } : user,
    awaitedGames: fresh ? null : state.awaitedGames,
  };
}

const wasShown = (state: State, game: Game) => state.shownResults.includes(game.session_id);
const markShown = (state: State, game: Game): State => ({
  ...state,
  shownResults: [...state.shownResults, game.session_id],
});

export const currentMovie = (game: Game) => game.chain.at(-1)?.movie ?? null;

export function playersOf(game: Game, userId: string | undefined): { me: Player; rival: Player } {
  const [first, second] = game.players;
  return second.id === userId ? { me: second, rival: first } : { me: first, rival: second };
}

function playing(game: Game, now: number, previous: Phase): Playing {
  const same =
    previous.name === "playing" && previous.game.session_id === game.session_id ? previous : null;
  const sameTurn =
    same !== null &&
    same.game.chain.length === game.chain.length &&
    same.game.current_turn_user_id === game.current_turn_user_id;
  return {
    name: "playing",
    game,
    startsAt: now + game.starts_in_ms,
    deadline: now + game.starts_in_ms + game.turn_remaining_ms,
    blockUntil: now + game.block_remaining_ms,
    blockLate: false,
    bonus: sameTurn ? same.bonus : null,
    rejection: sameTurn ? same.rejection : null,
  };
}

function ended({ winner_id, reason, game, ratings }: GameResult, userId: string | undefined): Ended {
  const outcome = winner_id === null ? "none" : winner_id === userId ? "win" : "loss";
  const rating = ratings?.find(({ player_id }) => player_id === userId) ?? null;
  return { name: "ended", outcome, reason, game, rating };
}

const MISSED_TEXTS: Record<Ended["outcome"], string> = {
  win: "Прошлая игра закончилась без вас: вы победили.",
  loss: "Прошлая игра закончилась без вас: вы проиграли.",
  none: "Прошлая игра отменена из-за сбоя. В статистику она не идёт.",
  unknown: "Прошлая игра закончилась.",
};

const opened = (invite: Invite): OwnInvite => ({ status: "open", code: invite.code });

/** Что стало со своей ссылкой, пока мы были без связи. */
function restoreInvite(mine: OwnInvite | null, stored: Invite | null): OwnInvite | null {
  if (stored) {
    return mine?.status === "cancelling" ? { status: "cancelling", code: stored.code } : opened(stored);
  }
  // Открытой ссылки на сервере больше нет: истекла или пропала при его перезапуске.
  if (mine?.status === "open") return { status: "expired", code: null };
  return mine?.status === "cancelling" ? null : mine;
}

function onHello(
  state: State,
  payload: Extract<ServerMessage, { type: "hello" }>["payload"],
  now: number,
): State {
  const { user, searching, game, last_result } = payload;
  const next: State = {
    ...withUser(state, user),
    auth: "ready",
    connection: "online",
    pending: null,
    invite: game ? null : restoreInvite(state.invite, payload.invite),
    join: game ? null : state.join,
  };
  const { phase } = state;
  if (game) return { ...withoutStartFailure(next), phase: playing(game, now, phase) };
  if (last_result && !wasShown(state, last_result.game)) {
    const result = ended(last_result, user.id);
    if (phase.name !== "searching") {
      // Счёт в базе мог ещё не обновиться, а новый рейтинг есть в самом итоге.
      const known = result.rating ? { ...user, rating: result.rating.after } : user;
      return { ...markShown(next, last_result.game), user: known, phase: result };
    }
    // Человек уже ищет новую игру: сообщаем итог, но поиск не прерываем.
    const told = markShown(withNotice(state, MISSED_TEXTS[result.outcome]), last_result.game);
    return onHello(told, { ...payload, last_result: null }, now);
  }

  switch (phase.name) {
    case "playing":
      return {
        ...next,
        phase: { name: "ended", outcome: "unknown", reason: "unknown", game: phase.game, rating: null },
      };
    case "searching":
      if (phase.cancelling && !searching) return { ...next, phase: IDLE };
      return { ...next, phase: { ...phase, confirmed: searching } };
    case "idle":
      return searching
        ? { ...next, phase: { name: "searching", since: now, confirmed: true, cancelling: false } }
        : next;
    case "ended":
      return next;
  }
}

function onServer(state: State, message: ServerMessage, now: number): State {
  const { phase } = state;
  switch (message.type) {
    case "hello":
      return onHello(state, message.payload, now);

    case "search_started":
      return phase.name === "searching"
        ? { ...withoutStartFailure(state), phase: { ...phase, confirmed: true } }
        : {
            ...withoutStartFailure(state),
            phase: { name: "searching", since: now, confirmed: true, cancelling: false },
          };

    case "search_cancelled":
      return phase.name === "searching" ? { ...state, phase: IDLE } : state;

    case "game_started":
      return {
        ...state,
        pending: null,
        invite: null,
        join: null,
        phase: playing(message.payload.game, now, phase),
      };

    case "invite_created":
      return { ...state, invite: opened(message.payload.invite) };

    case "invite_cancelled":
      if (message.payload.reason === "expired") {
        return { ...state, invite: { status: "expired", code: null } };
      }
      // Ответ на прошлую отмену, а человек уже просит новую ссылку.
      return state.invite?.status === "creating" ? state : { ...state, invite: null };

    case "turn_update": {
      const { game, event } = message.payload;
      if (phase.name === "ended" && phase.game.session_id === game.session_id) return state;
      const next = playing(game, now, phase);
      if (event === "time" || event === "block") {
        // Ход тот же: всё, что человек успел начать, продолжается.
        return {
          ...state,
          pending: state.pending?.type === event ? null : state.pending,
          phase: event === "time" ? { ...next, bonus: { at: now } } : next,
        };
      }
      return {
        ...state,
        pending: state.pending?.type === "surrender" ? state.pending : null,
        phase: next,
      };
    }

    case "move_rejected": {
      if (phase.name !== "playing") return state;
      const { reason, message: text, movie } = message.payload;
      const tried = state.pending?.type === "move" ? state.pending.movie : null;
      const rejection: Rejection = {
        id: (phase.rejection?.id ?? 0) + 1,
        reason,
        message: text,
        movie: movie ?? tried,
      };
      return {
        ...state,
        pending: state.pending?.type === "surrender" ? state.pending : null,
        phase: { ...phase, game: { ...phase.game, move_checking: false }, rejection },
      };
    }

    case "hint_revealed": {
      if (phase.name !== "playing") return state;
      const { movie_id, persons, hints_left } = message.payload;
      const players = phase.game.players.map((player) =>
        player.id === state.user?.id ? { ...player, hints_left } : player,
      ) as Game["players"];
      return {
        ...state,
        pending: state.pending?.type === "hint" ? null : state.pending,
        phase: { ...phase, game: { ...phase.game, players, hint: { movie_id, persons } } },
      };
    }

    case "page_warning":
      if (phase.name !== "playing") return state;
      return {
        ...state,
        phase: {
          ...phase,
          game: { ...phase.game, page_warnings_left: message.payload.warnings_left },
        },
      };

    case "player_status": {
      if (phase.name !== "playing") return state;
      const { player_id, connected } = message.payload;
      const players = phase.game.players.map((player) =>
        player.id === player_id ? { ...player, connected } : player,
      ) as Game["players"];
      return { ...state, phase: { ...phase, game: { ...phase.game, players } } };
    }

    case "game_ended": {
      const { game, winner_id } = message.payload;
      if (wasShown(state, game)) return state;
      const counted = winner_id !== null && state.user !== null;
      const phase = ended(message.payload, state.user?.id);
      return {
        ...markShown(state, game),
        pending: null,
        phase,
        user:
          state.user && phase.rating ? { ...state.user, rating: phase.rating.after } : state.user,
        // Прошлая игра могла ещё не попасть в счёт, тогда ждём обе.
        awaitedGames: counted
          ? (state.awaitedGames ?? gamesOf(state.user!)) + 1
          : state.awaitedGames,
      };
    }

    case "error": {
      const { code, message: text } = message.payload;
      // Отказ во входе по ссылке показывает её страница. Остального он не меняет.
      if (state.join && state.join.error === null) {
        return { ...state, join: { ...state.join, error: code } };
      }
      // О проверке чужого фильма мы не знаем заранее, поэтому это не ошибка игрока.
      if (code === "bad_message" && phase.name === "playing" && state.pending?.type === "block") {
        return { ...state, pending: null, phase: { ...phase, blockLate: true } };
      }
      // Запрос поиска разминулся с началом игры: мы уже в ней, объяснять нечего.
      if (code === "already_in_game" && phase.name === "playing") return state;
      let next: Phase = phase;
      if (phase.name === "searching") {
        // Заявка не принята, или сервер считает нас игроком: ждать соперника бессмысленно.
        next =
          !phase.confirmed || code === "already_in_game" ? IDLE : { ...phase, cancelling: false };
      }
      if (phase.name === "playing" && code === "block_unavailable") next = { ...phase, blockUntil: 0 };
      const about = ERROR_ABOUT[code];
      // Вне игры no_game значит, что она не началась. Причину знает только сервер.
      const base: State = {
        ...state,
        pending: about && state.pending?.type !== about ? state.pending : null,
        phase: next,
        // Ссылку создать не вышло. Уже готовая остаётся в силе.
        invite: state.invite?.status === "creating" ? null : state.invite,
      };
      if (code === "no_game" && phase.name !== "playing" && text) {
        // Тот же отказ повторно: сообщение уже на экране, заново его не показываем.
        if (state.notice?.startFailed && state.notice.text === text) return base;
        const id = (state.notice?.id ?? 0) + 1;
        return { ...base, notice: { id, text, startFailed: true } };
      }
      return withNotice(base, ERROR_TEXTS[code] ?? text);
    }

    default:
      return state; // Неизвестное сообщение более нового сервера.
  }
}

export function reducer(state: State, action: Action): State {
  switch (action.type) {
    case "auth_loading":
      return { ...state, auth: "loading" };
    case "auth_failed":
      return { ...state, auth: "error" };
    case "signed_in":
      return {
        ...withUser(state, action.user),
        auth: "ready",
        phase: state.user?.id === action.user.id ? state.phase : IDLE,
        invite: state.user?.id === action.user.id ? state.invite : null,
        pending: null,
        notice: null,
      };
    case "signed_out": {
      const next: State = {
        ...initialState,
        auth: "ready",
        notice: state.notice,
        shownResults: state.shownResults,
      };
      return action.notice ? withNotice(next, action.notice) : { ...next, notice: null };
    }
    case "user_updated":
      return state.user?.id === action.user.id ? withUser(state, action.user) : state;
    case "stats_gave_up":
      return { ...state, awaitedGames: null };
    case "connection":
      return {
        ...state,
        connection: action.status,
        pending: null,
        invite: action.status === "replaced" ? null : state.invite,
        join: action.status === "replaced" ? null : state.join,
        phase:
          action.status === "replaced" && state.phase.name === "searching" ? IDLE : state.phase,
      };
    case "search_requested":
      if (state.phase.name === "searching" || state.phase.name === "playing") return state;
      return {
        ...state,
        notice: state.notice?.startFailed ? state.notice : null,
        invite: null, // Сервер отменит ссылку сам: действует последнее решение.
        phase: { name: "searching", since: action.now, confirmed: false, cancelling: false },
      };
    case "invite_requested":
      return {
        ...state,
        notice: null,
        invite: { status: "creating", code: null },
        phase: state.phase.name === "searching" ? IDLE : state.phase,
      };
    case "invite_cancel_requested": {
      const { invite } = state;
      return {
        ...state,
        invite: invite?.status === "open" ? { ...invite, status: "cancelling" } : null,
      };
    }
    case "join_requested":
      return { ...state, notice: null, join: { code: action.code, error: null } };
    case "join_forgotten":
      return { ...state, join: null };
    case "cancel_requested":
      if (state.phase.name !== "searching") return state;
      // Без соединения сервер уже снял нас с очереди.
      return { ...state, phase: action.sent ? { ...state.phase, cancelling: true } : IDLE };
    case "sent":
      return {
        ...state,
        notice: null,
        pending: action.pending,
        phase:
          action.pending.type === "move" && state.phase.name === "playing"
            ? { ...state.phase, rejection: null }
            : state.phase,
      };
    case "notice":
      return withNotice(state, action.text);
    case "notice_closed":
      return { ...state, notice: null };
    case "server":
      return onServer(state, action.message, action.now);
  }
}
