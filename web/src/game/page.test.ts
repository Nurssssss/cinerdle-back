import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Game, ServerMessage } from "../api/types";
import { FakeSocket, respond } from "../test/FakeSocket";
import { game, user } from "../test/fixtures";
import { resetPage, setDevice, setFocused, setVisible } from "../test/page";
import { GameClient } from "./client";

const receive = (message: ServerMessage) => FakeSocket.last.receive(message);
const hello = (value: Game | null = null) =>
  receive({
    type: "hello",
    payload: { user: user(), searching: false, game: value, last_result: null, invite: null },
  });
const started = () => receive({ type: "game_started", payload: { game: game() } });
/** Что сказали серверу о странице в текущем соединении. */
const told = () => FakeSocket.last.pages;

beforeEach(() => {
  vi.useFakeTimers();
  vi.spyOn(Math, "random").mockReturnValue(0);
  FakeSocket.install();
  vi.stubGlobal("fetch", async () => respond(200, { user: user() }));
  setDevice("mouse");
  setVisible(true);
  setFocused(true);
});
afterEach(() => {
  resetPage();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function online(value: Game | null = null, url = "ws://test") {
  const client = new GameClient(url);
  await client.init();
  hello(value);
  return client;
}

describe("страница видна или нет", () => {
  it("сообщает после hello, после начала игры и сразу при каждой смене", async () => {
    await online();
    expect(told()).toEqual([true]);
    started();
    expect(told()).toEqual([true, true]);
    setVisible(false);
    expect(told()).toEqual([true, true, false]);
    setVisible(true);
    expect(told()).toEqual([true, true, false, true]);
  });

  it("закрытие страницы: одно сообщение, хотя событий два", async () => {
    await online(game());
    window.dispatchEvent(new Event("pagehide"));
    setVisible(false);
    expect(told()).toEqual([true, false]);
  });

  // События страницы слышат и клиенты прошлых тестов, поэтому считаем только свои соединения.
  const own = (url: string) => FakeSocket.all.filter((socket) => socket.url === url);

  it("возврат из кэша браузера: новое соединение и новое состояние", async () => {
    await online(game(), "ws://cache");
    window.dispatchEvent(new Event("pagehide"));
    window.dispatchEvent(Object.assign(new Event("pageshow"), { persisted: true }));
    expect(own("ws://cache")).toHaveLength(2);
    const socket = own("ws://cache")[1]!;
    socket.receive({
      type: "hello",
      payload: { user: user(), searching: false, game: game(), last_result: null, invite: null },
    });
    expect(socket.pages).toEqual([true]);
  });

  it("возврат из кэша не отбирает игру у другой вкладки", async () => {
    await online(game(), "ws://other-tab");
    FakeSocket.last.fail(4001);
    window.dispatchEvent(Object.assign(new Event("pageshow"), { persisted: true }));
    expect(own("ws://other-tab")).toHaveLength(1);
  });

  it("ушёл без связи: после переподключения сервер узнаёт правду", async () => {
    await online(game());
    FakeSocket.last.fail();
    setVisible(false);
    await vi.advanceTimersByTimeAsync(500);
    hello(game());
    expect(told()).toEqual([false]);
  });

  it("игра нашлась, пока вкладка в фоне", async () => {
    await online();
    setVisible(false);
    started();
    expect(told()).toEqual([true, false, false]);
  });
});

describe("фокус окна на компьютере", () => {
  it("короткая потеря не считается, долгая считается", async () => {
    await online(game());
    setFocused(false);
    await vi.advanceTimersByTimeAsync(2_900);
    setFocused(true);
    await vi.advanceTimersByTimeAsync(10_000);
    expect(told()).toEqual([true]);
    setFocused(false);
    await vi.advanceTimersByTimeAsync(3_000);
    expect(told()).toEqual([true, false]);
    setFocused(true);
    expect(told()).toEqual([true, false, true]);
  });

  it("игра началась, пока человек в соседнем окне: он её ещё не видел", async () => {
    await online();
    setFocused(false);
    started();
    expect(told()).toEqual([true, false]);
    await vi.advanceTimersByTimeAsync(10_000);
    expect(told()).toEqual([true, false]);
    setFocused(true);
    expect(told()).toEqual([true, false, true]);
  });

  it("на телефоне потеря фокуса ничего не значит: клавиатура, поворот, шторка", async () => {
    setDevice("touch");
    await online(game());
    setFocused(false);
    window.dispatchEvent(new Event("resize"));
    await vi.advanceTimersByTimeAsync(10_000);
    expect(told()).toEqual([true]);
  });
});

it("предупреждение остаётся в игре", async () => {
  const client = await online(game());
  receive({ type: "page_warning", payload: { warnings_left: 0 } });
  expect(client.getState().phase).toMatchObject({ game: { page_warnings_left: 0 } });
});
