import { describe, expect, it } from "vitest";
import type { ServerMessage, WsErrorCode } from "../api/types";
import { game, move, movie, user } from "../test/fixtures";
import { initialState, reducer, type Action, type Playing, type State } from "./state";

const run = (state: State, ...actions: Action[]) => actions.reduce(reducer, state);
const server = (message: ServerMessage, now = 1000): Action => ({ type: "server", message, now });
const hello = (extra: Partial<Extract<ServerMessage, { type: "hello" }>["payload"]> = {}) =>
  server({ type: "hello", payload: { user: user(), searching: false, game: null, last_result: null, invite: null, ...extra } });

const online = run(initialState, { type: "signed_in", user: user() }, hello());
const searching = run(online, { type: "search_requested", now: 0 });
const inGame = run(online, server({ type: "game_started", payload: { game: game() } }));
const playing = (state: State) => {
  expect(state.phase.name).toBe("playing");
  return state.phase as Playing;
};
const picked: Action = { type: "sent", pending: { type: "move", movie: movie(5) } };
const rejected = server({
  type: "move_rejected",
  payload: { reason: "not_connected", movie: null, message: "нет связи" },
});

describe("hello", () => {
  it("включает соединение и обновляет пользователя", () => {
    const state = run(initialState, hello({ user: user({ wins: 3 }) }));
    expect(state).toMatchObject({ auth: "ready", connection: "online", user: { wins: 3 } });
  });
  it("восстанавливает игру и считает срок от момента получения", () => {
    const state = run(online, hello({ game: game({ turn_remaining_ms: 12_000 }) }));
    expect(playing(state).deadline).toBe(13_000);
  });
  it("в той же игре сохраняет причину отказа, подсказку берёт из игры", () => {
    const hint = { movie_id: 1, persons: [] };
    const state = run(
      inGame,
      picked,
      rejected,
      { type: "connection", status: "lost" },
      hello({ game: game({ hint }) }),
    );
    expect(playing(state)).toMatchObject({ game: { hint }, rejection: { reason: "not_connected" } });
  });
  it.each([
    ["me", "timeout", "win"],
    ["rival", "surrender", "loss"],
    [null, "cancelled", "none"],
  ] as const)("last_result: победитель %s, причина %s: %s", (winner_id, reason, outcome) => {
    const message = hello({ last_result: { winner_id, reason, game: game(), ratings: null } });
    // И после обрыва, и после обновления страницы.
    for (const before of [inGame, initialState]) {
      expect(run(before, message).phase).toMatchObject({ name: "ended", outcome, reason });
    }
  });
  it("last_result не прерывает новый поиск, но сообщается", () => {
    const state = run(
      searching,
      hello({ last_result: { winner_id: "rival", reason: "timeout", game: game(), ratings: null } }),
    );
    expect(state.phase).toMatchObject({ name: "searching", confirmed: false });
    expect(state.notice?.text).toContain("вы проиграли");
  });
  it("игра исчезла без итога: счёт не толкуем, итог неизвестен", () => {
    const state = run(inGame, hello({ user: user({ wins: 1 }) }));
    expect(state.phase).toMatchObject({ name: "ended", outcome: "unknown", reason: "unknown" });
  });
  it("продолжает поиск, но помечает заявку неподтверждённой", () => {
    const state = run(searching, server({ type: "search_started", payload: {} }), hello());
    expect(state.phase).toMatchObject({ name: "searching", confirmed: false });
  });
  it("завершает отмену, если сервер уже не ищет", () => {
    const state = run(searching, { type: "cancel_requested", sent: true }, hello());
    expect(state.phase.name).toBe("idle");
  });
  it("подхватывает идущий поиск", () => {
    expect(run(online, hello({ searching: true })).phase).toMatchObject({
      name: "searching",
      confirmed: true,
    });
  });
});

describe("поиск", () => {
  it("search_started подтверждает, search_cancelled прекращает", () => {
    const started = run(searching, server({ type: "search_started", payload: {} }));
    expect(started.phase).toMatchObject({ name: "searching", since: 0, confirmed: true });
    const cancelled = run(started, server({ type: "search_cancelled", payload: {} }));
    expect(cancelled.phase.name).toBe("idle");
  });
  it("игра, начавшаяся во время отмены, важнее отмены", () => {
    const state = run(
      searching,
      { type: "cancel_requested", sent: true },
      server({ type: "game_started", payload: { game: game() } }),
      server({ type: "search_cancelled", payload: {} }),
    );
    expect(state.phase.name).toBe("playing");
  });
  it("отмена без связи срабатывает сразу", () => {
    expect(run(searching, { type: "cancel_requested", sent: false }).phase.name).toBe("idle");
  });
  it("игра не началась: показаны слова сервера, поиск можно повторить", () => {
    const text = "Не удалось начать игру, попробуйте ещё раз через минуту";
    const failed = run(
      searching,
      server({ type: "search_started", payload: {} }),
      server({ type: "search_cancelled", payload: {} }),
      server({ type: "error", payload: { code: "no_game", message: text } }),
    );
    expect(failed).toMatchObject({ phase: { name: "idle" }, notice: { text } });
    const again = run(failed, { type: "search_requested", now: 5 });
    expect(again).toMatchObject({ phase: { name: "searching", since: 5 }, notice: { text } });
    // Первые секунды сервер отвечает тем же: сообщение не пропадает и не появляется заново.
    const refused = run(
      again,
      server({ type: "search_cancelled", payload: {} }),
      server({ type: "error", payload: { code: "no_game", message: text } }),
    );
    expect(refused.phase.name).toBe("idle");
    expect(refused.notice).toBe(failed.notice);
    // Поиск пошёл или игра началась: сообщение устарело.
    expect(run(again, server({ type: "search_started", payload: {} })).notice).toBeNull();
    expect(run(again, hello({ game: game() })).notice).toBeNull();
  });
  it("отказ в заявке возвращает на главную с причиной", () => {
    const state = run(
      searching,
      server({ type: "error", payload: { code: "rate_limited", message: "" } }),
    );
    expect(state.phase.name).toBe("idle");
    expect(state.notice?.text).toContain("Слишком много");
  });
});

describe("игра", () => {
  it("already_in_game во время игры: ответ на опоздавший запрос поиска, игре не мешает", () => {
    const state = run(inGame, picked);
    const late = server({ type: "error", payload: { code: "already_in_game", message: "" } });
    expect(run(state, late)).toBe(state);
  });
  it("turn_update move меняет фильм, срок и сбрасывает всё от прошлого хода", () => {
    const next = game({ current_turn_user_id: "rival", chain: [...game().chain, move(5, "me")] });
    const state = run(
      inGame,
      server({ type: "hint_revealed", payload: { movie_id: 1, persons: [], hints_left: 0 } }),
      picked,
      rejected,
      picked,
      server({ type: "turn_update", payload: { game: next, event: "move" } }, 5000),
    );
    expect(state.pending).toBeNull();
    expect(playing(state)).toMatchObject({ deadline: 35_000, rejection: null, game: { hint: null } });
    expect(playing(state).game.chain).toHaveLength(2);
  });
  it("turn_update skip: подсказка та, что прислал сервер", () => {
    const hint = { movie_id: 1, persons: [] };
    const next = game({ current_turn_user_id: "rival", hint });
    const state = run(
      inGame,
      server({ type: "turn_update", payload: { game: next, event: "skip" } }),
    );
    expect(playing(state).game).toMatchObject({ current_turn_user_id: "rival", hint });
  });
  it.each(["not_connected", "already_used", "blocked", "movie_not_found", "check_failed"] as const)(
    "move_rejected %s показывает причину и не трогает таймер",
    (reason) => {
      const state = run(
        inGame,
        picked,
        server({ type: "move_rejected", payload: { reason, movie: null, message: "" } }, 9000),
      );
      expect(state.pending).toBeNull();
      expect(playing(state).deadline).toBe(31_000);
      expect(playing(state).rejection).toMatchObject({ reason, movie: { id: 5 } });
    },
  );
  it("новая попытка убирает прошлую причину", () => {
    expect(playing(run(inGame, picked, rejected, picked)).rejection).toBeNull();
  });
  it.each([0, 2])("hint_revealed ставит остаток %i из сообщения только взявшему", (hints_left) => {
    const state = run(
      inGame,
      { type: "sent", pending: { type: "hint" } },
      server({ type: "hint_revealed", payload: { movie_id: 1, persons: [], hints_left } }),
    );
    expect(state.pending).toBeNull();
    expect(playing(state).game.hint).toEqual({ movie_id: 1, persons: [] });
    expect(playing(state).game.players.map((p) => p.hints_left)).toEqual([hints_left, 2]);
  });
  it("player_status меняет связь соперника", () => {
    const state = run(
      inGame,
      server({ type: "player_status", payload: { player_id: "rival", connected: false } }),
    );
    expect(playing(state).game.players.map((p) => p.connected)).toEqual([true, false]);
  });
  it.each([
    ["me", "timeout", "win"],
    ["rival", "surrender", "loss"],
    [null, "cancelled", "none"],
  ] as const)("game_ended: победитель %s, причина %s: %s", (winner_id, reason, outcome) => {
    const ended = server({ type: "game_ended", payload: { winner_id, reason, game: game(), ratings: null } });
    const state = run(inGame, ended);
    expect(state.phase).toMatchObject({ name: "ended", outcome, reason });
    // Запоздавший ход той же игры не оживляет её.
    const late = server({ type: "turn_update", payload: { game: game(), event: "move" } });
    expect(run(state, late).phase.name).toBe("ended");
  });
  it.each<WsErrorCode>([
    "not_your_turn",
    "no_game",
    "no_skips",
    "bad_message",
    "rate_limited",
  ])("error %s снимает ожидание и объясняет, игра остаётся", (code) => {
    const state = run(
      inGame,
      { type: "sent", pending: { type: "skip" } },
      server({ type: "error", payload: { code, message: "" } }),
    );
    expect(state.pending).toBeNull();
    expect(state.phase.name).toBe("playing");
    expect(state.notice?.text).toBeTruthy();
  });
});

describe("проверка хода", () => {
  const checking = run(online, hello({ game: game({ move_checking: true }) }));
  it("отказ заканчивает проверку", () => {
    expect(playing(checking).game.move_checking).toBe(true);
    expect(playing(run(checking, rejected)).game.move_checking).toBe(false);
  });
  it("отказ не отменяет уже отправленную сдачу", () => {
    const state = run(checking, { type: "sent", pending: { type: "surrender" } }, rejected);
    expect(state.pending).toEqual({ type: "surrender" });
  });
});

describe("повторный итог", () => {
  const result = { winner_id: "rival", reason: "timeout", game: game(), ratings: null } as const;
  const finished = run(inGame, server({ type: "game_ended", payload: result }));
  const repeat = hello({ last_result: result });

  it("не показывается второй раз на экране итога и после ухода в поиск", () => {
    expect(run(finished, repeat).phase).toBe(finished.phase);
    const again = run(finished, { type: "search_requested", now: 0 });
    expect(run(again, repeat)).toMatchObject({ phase: { name: "searching" }, notice: null });
    const idle = run(again, { type: "cancel_requested", sent: false });
    expect(run(idle, repeat).phase.name).toBe("idle");
    expect(run(idle, server({ type: "game_ended", payload: result })).phase.name).toBe("idle");
  });
  it("не выдаётся за итог новой игры", () => {
    const next = run(
      finished,
      server({ type: "game_started", payload: { game: game({ session_id: "g2" }) } }),
    );
    expect(run(next, server({ type: "game_ended", payload: result })).phase.name).toBe("playing");
    expect(run(next, repeat).phase).toMatchObject({
      outcome: "unknown",
      game: { session_id: "g2" },
    });
  });
  it("итог, показанный уведомлением, тоже считается показанным", () => {
    const told = run(searching, repeat);
    expect(run(told, repeat).notice).toBe(told.notice);
  });
  it("помнится после выхода; итог другой игры показывается", () => {
    const out = run(finished, { type: "signed_out" }, repeat);
    expect(out.phase.name).toBe("idle");
    const other = hello({ last_result: { ...result, game: game({ session_id: "g2" }) } });
    expect(run(out, other).phase.name).toBe("ended");
  });
  it("после неизвестного итога настоящий показывается", () => {
    expect(run(inGame, hello(), repeat).phase).toMatchObject({ outcome: "loss" });
  });
});

describe("соединение и сессия", () => {
  it("обрыв снимает ожидание ответа, игра остаётся", () => {
    const state = run(inGame, picked, { type: "connection", status: "lost" });
    expect(state).toMatchObject({ pending: null, connection: "lost", phase: { name: "playing" } });
  });
  it("вход под другим пользователем сбрасывает игру, под тем же нет", () => {
    expect(run(inGame, { type: "signed_in", user: user({ id: "x" }) }).phase.name).toBe("idle");
    expect(run(inGame, { type: "signed_in", user: user() }).phase.name).toBe("playing");
  });
  it("неизвестное сообщение не ломает состояние", () => {
    const strange = { type: "future", payload: {} } as unknown as ServerMessage;
    expect(run(inGame, server(strange))).toBe(inGame);
  });
});

describe("помощь", () => {
  const rivalTurn = game({
    current_turn_user_id: "rival",
    chain: [...game().chain, move(5, "me")],
    block_remaining_ms: 10_000,
  });
  const update = (value: ReturnType<typeof game>, event: "time" | "block", now = 5000) =>
    server({ type: "turn_update", payload: { game: value, event } }, now);
  const error = (code: WsErrorCode) => server({ type: "error", payload: { code, message: "" } });
  const longer = game({ turn_remaining_ms: 41_000 });

  it.each(["time", "block"] as const)("%s не трогает ход, который ещё проверяется, и отказ", (event) => {
    const state = run(inGame, rejected, update(longer, event));
    expect(playing(state)).toMatchObject({ deadline: 46_000, rejection: { reason: "not_connected" } });
    const moving = run(inGame, picked, update(longer, event));
    expect(moving.pending).toMatchObject({ type: "move" });
  });
  it.each(["time", "block"] as const)("%s снимает ожидание только своего нажатия", (event) => {
    const wait = (type: "time" | "block" | "hint" | "skip"): Action => ({ type: "sent", pending: { type } });
    expect(run(inGame, wait(event), update(longer, event)).pending).toBeNull();
    expect(run(inGame, wait("hint"), update(longer, event)).pending).toEqual({ type: "hint" });
    expect(run(inGame, wait("skip"), update(longer, event)).pending).toEqual({ type: "skip" });
  });
  it("прибавка помнится до конца хода, в том числе после обрыва", () => {
    const state = run(inGame, update(longer, "time"));
    expect(playing(state).bonus).toEqual({ at: 5000 });
    expect(playing(run(state, update(longer, "block", 6000))).bonus).toEqual({ at: 5000 });
    expect(playing(run(state, hello({ game: longer }))).bonus).toEqual({ at: 5000 });
    const next = server({ type: "turn_update", payload: { game: rivalTurn, event: "move" } });
    expect(playing(run(state, next)).bonus).toBeNull();
  });
  it("срок блока считается от получения, отказ его закрывает", () => {
    const state = run(online, hello({ game: rivalTurn }));
    expect(playing(state).blockUntil).toBe(11_000);
    const refused = run(state, { type: "sent", pending: { type: "block" } }, error("block_unavailable"));
    expect(refused.pending).toBeNull();
    expect(playing(refused).blockUntil).toBe(0);
    expect(refused.notice?.text).toMatch(/Блок/);
  });
  it("соперник уже отправил фильм: блок не потрачен, ошибки нет", () => {
    const state = run(
      online,
      hello({ game: rivalTurn }),
      { type: "sent", pending: { type: "block" } },
      error("bad_message"),
    );
    expect(state).toMatchObject({ pending: null, notice: null });
    expect(playing(state)).toMatchObject({ blockUntil: 11_000, blockLate: true });
  });
  it.each<WsErrorCode>(["no_time", "no_hints"])("%s не отменяет фильм, выбранный следом", (code) => {
    expect(run(inGame, picked, error(code)).pending).toMatchObject({ type: "move" });
  });
});

describe("рейтинг", () => {
  const ratings = [
    { player_id: "rival", before: 1000, after: 984 },
    { player_id: "me", before: 1000, after: 1016 },
  ];
  const win = server({
    type: "game_ended",
    payload: { winner_id: "me", reason: "timeout", game: game(), ratings },
  });
  it("пропущенный итог тоже обновляет рейтинг", () => {
    const last_result = { winner_id: "me", reason: "timeout", game: game(), ratings } as const;
    const message = hello({ last_result: { ...last_result, ratings: [...ratings] } });
    expect(run(online, message).user?.rating).toBe(1016);
  });
  it("после итога новый сразу, запоздавший старый счёт его не откатывает", () => {
    const state = run(inGame, win);
    expect(state.user?.rating).toBe(1016);
    expect(state.phase).toMatchObject({ rating: { before: 1000, after: 1016 } });
    expect(run(state, { type: "user_updated", user: user() }).user?.rating).toBe(1016);
    const fresh = user({ wins: 1, rating: 1017 });
    expect(run(state, { type: "user_updated", user: fresh }).user?.rating).toBe(1017);
  });
});
