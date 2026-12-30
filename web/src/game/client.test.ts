import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { reconnectDelay, REPLACED_CODE } from "../api/socket";
import type { Game } from "../api/types";
import { FakeSocket, respond } from "../test/FakeSocket";
import { game, movie, user } from "../test/fixtures";
import { GameClient } from "./client";

const fetchMock = vi.fn<typeof fetch>();
const hello = (value: Game | null = null) =>
  FakeSocket.last.receive({
    type: "hello",
    payload: { user: user(), searching: false, game: value, last_result: null, invite: null },
  });

beforeEach(() => {
  vi.useFakeTimers();
  FakeSocket.install();
  fetchMock.mockReset().mockImplementation(async () => respond(200, { user: user() }));
  vi.stubGlobal("fetch", fetchMock);
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function start(value: Game | null = null, url = "ws://test/api/v1/ws") {
  const client = new GameClient(url);
  await client.init();
  hello(value);
  return client;
}

it("пауза растёт и ограничена", () => {
  expect([0, 1, 2, 3, 4, 9].map((n) => reconnectDelay(n, 0))).toEqual([
    500, 1000, 2000, 4000, 8000, 8000,
  ]);
  expect(reconnectDelay(0, 1)).toBe(650);
});

describe("запуск", () => {
  it("без сессии соединение не открывается", async () => {
    fetchMock.mockResolvedValue(respond(401, { error: { code: "unauthorized", message: "" } }));
    const client = new GameClient("ws://test");
    await client.init();
    expect(client.getState()).toMatchObject({ auth: "ready", user: null });
    expect(FakeSocket.all).toHaveLength(0);
  });
  it("недоступный сервер: ошибка, а не гость", async () => {
    fetchMock.mockRejectedValue(new TypeError("сеть"));
    const client = new GameClient("ws://test");
    await client.init();
    expect(client.getState().auth).toBe("error");
  });
});

describe("переподключение", () => {
  it("повторяет с растущей паузой, после hello пауза снова короткая", async () => {
    vi.spyOn(Math, "random").mockReturnValue(0);
    const client = await start(game());
    FakeSocket.last.fail();
    expect(client.getState().connection).toBe("lost");
    await vi.advanceTimersByTimeAsync(499);
    expect(FakeSocket.all).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(FakeSocket.all).toHaveLength(2);

    FakeSocket.last.fail();
    await vi.advanceTimersByTimeAsync(999);
    expect(FakeSocket.all).toHaveLength(2);
    await vi.advanceTimersByTimeAsync(1);
    expect(FakeSocket.all).toHaveLength(3);

    hello(game({ turn_remaining_ms: 9000 }));
    expect(client.getState()).toMatchObject({ connection: "online", phase: { name: "playing" } });
    FakeSocket.last.fail();
    await vi.advanceTimersByTimeAsync(500);
    expect(FakeSocket.all).toHaveLength(4);
  });

  it("после 4001 не переподключается, пока не попросят", async () => {
    // Событие online слышат и клиенты прошлых тестов, поэтому считаем только свои соединения.
    const own = () => FakeSocket.all.filter((socket) => socket.url === "ws://replaced");
    const client = await start(game(), "ws://replaced");
    FakeSocket.last.fail(REPLACED_CODE);
    await vi.advanceTimersByTimeAsync(120_000);
    window.dispatchEvent(new Event("online"));
    expect(own()).toHaveLength(1);
    expect(client.getState().connection).toBe("replaced");
    client.connect();
    expect(own()).toHaveLength(2);
  });

  it("если сессия кончилась, перестаёт пытаться", async () => {
    const client = await start();
    FakeSocket.last.fail();
    fetchMock.mockImplementation(async () =>
      respond(401, { error: { code: "unauthorized", message: "" } }),
    );
    await vi.advanceTimersByTimeAsync(1000);
    FakeSocket.last.fail();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(FakeSocket.all).toHaveLength(2);
    expect(client.getState().user).toBeNull();
    expect(client.getState().notice?.text).toContain("Сессия закончилась");
  });

  it("молчащее соединение без hello заменяется", async () => {
    const client = new GameClient("ws://test");
    await client.init();
    await vi.advanceTimersByTimeAsync(11_000);
    expect(FakeSocket.all.length).toBeGreaterThan(1);
  });

  it("без связи ход не отправляется", async () => {
    const client = await start(game());
    FakeSocket.last.fail();
    client.move(movie(5));
    expect(FakeSocket.last.sent).toEqual([]);
    expect(client.getState()).toMatchObject({ pending: null });
    expect(client.getState().notice?.text).toContain("Нет связи");
  });

  it("сервер замолчал после конца хода: соединение открывается заново", async () => {
    await start(game({ turn_remaining_ms: 1000 }));
    await vi.advanceTimersByTimeAsync(8_999);
    expect(FakeSocket.all).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(FakeSocket.all).toHaveLength(2);
  });
});

describe("команды", () => {
  it("поиск, начатый до соединения, уходит после hello и повторяется после обрыва", async () => {
    const client = new GameClient("ws://test");
    await client.init();
    client.startSearch();
    expect(FakeSocket.last.sent).toEqual([]);
    hello();
    expect(FakeSocket.last.sent).toEqual([{ type: "find_match", payload: {} }]);
    FakeSocket.last.fail();
    await vi.advanceTimersByTimeAsync(1000);
    hello();
    expect(FakeSocket.last.sent).toEqual([{ type: "find_match", payload: {} }]);
  });

  it("шлёт ход и не даёт отправить второй до ответа", async () => {
    const client = await start(game());
    client.move(movie(5));
    client.move(movie(6));
    client.skip();
    expect(FakeSocket.last.sent).toEqual([{ type: "make_move", payload: { movie_id: 5 } }]);
  });

  it("ожидание подсказки не мешает ходить", async () => {
    const client = await start(game());
    client.hint();
    client.hint();
    client.move(movie(5));
    expect(FakeSocket.last.sent.map((m) => m.type)).toEqual(["request_hint", "make_move"]);
  });

  it("already_in_game при поиске не зацикливает заявки", async () => {
    const client = await start();
    client.startSearch();
    FakeSocket.last.receive({ type: "error", payload: { code: "already_in_game", message: "" } });
    expect(FakeSocket.all).toHaveLength(2);
    hello();
    expect(FakeSocket.last.sent).toEqual([]);
    expect(client.getState().phase.name).toBe("idle");
  });

  it("после игры обновляет счёт", async () => {
    const client = await start(game());
    fetchMock.mockImplementation(async () => respond(200, { user: user({ wins: 1 }) }));
    FakeSocket.last.receive({
      type: "game_ended",
      payload: { winner_id: "me", reason: "timeout", game: game(), ratings: null },
    });
    await vi.advanceTimersByTimeAsync(0);
    expect(client.getState().user?.wins).toBe(1);
  });
});

describe("живость соединения во время поиска", () => {
  const started = () => FakeSocket.last.receive({ type: "search_started", payload: {} });
  const sent = () => FakeSocket.last.sent.map((message) => message.type);

  it("нет ответа на заявку: новое соединение и новая заявка", async () => {
    const client = await start();
    client.startSearch();
    await vi.advanceTimersByTimeAsync(7_999);
    expect(FakeSocket.all).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(FakeSocket.all).toHaveLength(2);
    hello();
    expect(sent()).toEqual(["find_match"]);
    expect(client.getState().phase.name).toBe("searching");
  });

  it("соединение умерло после search_started: проверка без ответа ведёт к новой заявке", async () => {
    const client = await start();
    client.startSearch();
    started();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(sent()).toEqual(["find_match", "find_match"]);
    expect(FakeSocket.all).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(8_000);
    expect(FakeSocket.all).toHaveLength(2);
    hello();
    expect(sent()).toEqual(["find_match"]);
    started();
    expect(client.getState().phase).toMatchObject({ name: "searching", confirmed: true });
  });

  it("пока сервер отвечает, соединение не меняется", async () => {
    const client = await start();
    client.startSearch();
    started();
    for (let i = 0; i < 12; i++) {
      await vi.advanceTimersByTimeAsync(10_000);
      started();
    }
    expect(FakeSocket.all).toHaveLength(1);
    expect(sent()).toHaveLength(13);
    expect(client.getState().phase).toMatchObject({ name: "searching", confirmed: true });
  });

  it("отмена без ответа завершается через переподключение", async () => {
    const client = await start();
    client.startSearch();
    started();
    client.cancelSearch();
    await vi.advanceTimersByTimeAsync(8_000);
    expect(FakeSocket.all).toHaveLength(2);
    hello();
    expect(sent()).toEqual([]);
    expect(client.getState().phase.name).toBe("idle");
  });

  it.each(["отмена", "игра", "выход"])("%s прекращает проверки", async (end) => {
    fetchMock.mockImplementation(async (path) =>
      String(path).endsWith("/logout")
        ? new Response(null, { status: 204 })
        : respond(200, { user: user() }),
    );
    const client = await start();
    client.startSearch();
    started();
    if (end === "отмена") {
      client.cancelSearch();
      FakeSocket.last.receive({ type: "search_cancelled", payload: {} });
    } else if (end === "игра") {
      FakeSocket.last.receive({ type: "game_started", payload: { game: game() } });
    } else await client.signOut();
    const before = sent().length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(FakeSocket.all).toHaveLength(1);
    expect(sent()).toHaveLength(before);
  });

  it("проверка разминулась с началом игры: игра продолжается без переподключения", async () => {
    const client = await start();
    client.startSearch();
    started();
    await vi.advanceTimersByTimeAsync(10_000);
    FakeSocket.last.receive({ type: "game_started", payload: { game: game() } });
    FakeSocket.last.receive({ type: "error", payload: { code: "already_in_game", message: "" } });
    expect(FakeSocket.all).toHaveLength(1);
    expect(client.getState()).toMatchObject({ phase: { name: "playing" }, notice: null });
  });
});

describe("проверка хода", () => {
  const types = () => FakeSocket.last.sent.map((message) => message.type);

  it("после переподключения ходить нельзя, сдаться можно", async () => {
    const client = await start(game({ move_checking: true }));
    client.move(movie(5));
    client.skip();
    client.hint();
    expect(types()).toEqual([]);
    client.surrender();
    client.surrender();
    expect(types()).toEqual(["leave_game"]);
  });

  it("сдаться можно, не дожидаясь ответа на свой ход", async () => {
    const client = await start(game());
    client.move(movie(5));
    client.surrender();
    expect(types()).toEqual(["make_move", "leave_game"]);
  });

  it("долгая проверка после конца хода не считается обрывом", async () => {
    await start(game({ move_checking: true, turn_remaining_ms: 1000 }));
    await vi.advanceTimersByTimeAsync(15_999);
    expect(FakeSocket.all).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(FakeSocket.all).toHaveLength(2);
  });
});

it("показанный итог узнаётся и после обновления страницы", async () => {
  const last_result = { winner_id: "me", reason: "timeout", game: game(), ratings: null } as const;
  const deliver = () =>
    FakeSocket.last.receive({
      type: "hello",
      payload: { user: user(), searching: false, game: null, last_result, invite: null },
    });
  const first = new GameClient("ws://test");
  await first.init();
  deliver();
  expect(first.getState().phase.name).toBe("ended");
  const second = new GameClient("ws://test");
  await second.init();
  deliver();
  expect(second.getState().phase.name).toBe("idle");
});

describe("счёт обновился позже итога", () => {
  const finish = (winner_id: string | null) =>
    FakeSocket.last.receive({
      type: "game_ended",
      payload: { winner_id, reason: winner_id ? "timeout" : "cancelled", game: game(), ratings: null },
    });

  it("перечитывается, пока не изменится", async () => {
    const client = await start(game());
    finish("me");
    await vi.advanceTimersByTimeAsync(0);
    expect(client.getState().awaitedGames).toBe(1);
    fetchMock.mockImplementation(async () => respond(200, { user: user({ wins: 1 }) }));
    await vi.advanceTimersByTimeAsync(2_000);
    expect(client.getState()).toMatchObject({ user: { wins: 1 }, awaitedGames: null });
    const calls = fetchMock.mock.calls.length;
    await vi.advanceTimersByTimeAsync(120_000);
    expect(fetchMock.mock.calls).toHaveLength(calls);
  });

  it("сбой сервера молча пережидается, попытки конечны", async () => {
    const client = await start(game());
    fetchMock.mockImplementation(async () => respond(500, { error: { code: "internal" } }));
    finish("rival");
    await vi.advanceTimersByTimeAsync(120_000);
    expect(client.getState()).toMatchObject({ awaitedGames: null, notice: null, user: { id: "me" } });
    expect(fetchMock.mock.calls.length).toBeLessThan(10);
  });

  it("после выхода не перечитывается и не сообщает о потерянной сессии", async () => {
    const client = await start(game());
    finish("me");
    await vi.advanceTimersByTimeAsync(0);
    fetchMock.mockImplementation(async (path) =>
      String(path).endsWith("/logout")
        ? new Response(null, { status: 204 })
        : respond(401, { error: { code: "unauthorized", message: "" } }),
    );
    await client.signOut();
    await vi.advanceTimersByTimeAsync(120_000);
    expect(client.getState().notice).toBeNull();
  });

  it("отменённая игра счёт не меняет, ждать нечего", async () => {
    const client = await start(game());
    finish(null);
    expect(client.getState().awaitedGames).toBeNull();
  });
});
