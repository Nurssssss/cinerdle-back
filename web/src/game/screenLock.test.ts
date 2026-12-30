import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { ServerMessage } from "../api/types";
import { FakeSocket, respond } from "../test/FakeSocket";
import { game, user } from "../test/fixtures";
import { resetPage, setVisible } from "../test/page";
import { GameClient } from "./client";
import { ScreenLock } from "./screenLock";

class Lock extends EventTarget {
  released = false;
  release = async () => {
    this.released = true;
    this.dispatchEvent(new Event("release"));
  };
}
let locks: Lock[];
let request: ReturnType<typeof vi.fn<() => Promise<Lock>>>;
const held = () => locks.filter((lock) => !lock.released).length;
const settle = () => vi.advanceTimersByTimeAsync(0);
const receive = async (message: ServerMessage) => {
  FakeSocket.last.receive(message);
  await settle();
};
/** Браузер сам снимает блокировку, когда вкладка скрыта. */
async function hide() {
  setVisible(false);
  for (const lock of locks) if (!lock.released) await lock.release();
}

beforeEach(() => {
  vi.useFakeTimers();
  FakeSocket.install();
  vi.stubGlobal("fetch", async () => respond(200, { user: user() }));
  locks = [];
  request = vi.fn(async () => {
    const lock = new Lock();
    locks.push(lock);
    return lock;
  });
  Object.defineProperty(navigator, "wakeLock", { value: { request }, configurable: true });
  setVisible(true);
});
afterEach(() => {
  resetPage();
  Reflect.deleteProperty(navigator, "wakeLock");
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function online() {
  const client = new GameClient("ws://test");
  await client.init();
  await receive({
    type: "hello",
    payload: { user: user(), searching: false, game: null, last_result: null, invite: null },
  });
  return client;
}

it("горит при поиске и в партии, после итога отпускает", async () => {
  const client = await online();
  expect(request).not.toHaveBeenCalled();
  client.startSearch();
  await settle();
  expect(held()).toBe(1);
  await receive({ type: "game_started", payload: { game: game() } });
  expect(held()).toBe(1);
  expect(request).toHaveBeenCalledTimes(1);
  await receive({ type: "game_ended", payload: { winner_id: "me", reason: "timeout", game: game(), ratings: null } });
  expect(held()).toBe(0);
});

it("горит, пока ждём друга; истёкшая ссылка отпускает", async () => {
  const client = await online();
  client.createInvite();
  await settle();
  expect(held()).toBe(1);
  await receive({ type: "invite_cancelled", payload: { reason: "expired" } });
  expect(held()).toBe(0);
});

it("игра ушла в другую вкладку: отпускает", async () => {
  await online();
  await receive({ type: "game_started", payload: { game: game() } });
  FakeSocket.last.fail(4001);
  await settle();
  expect(held()).toBe(0);
});

it("после возврата на страницу берёт снова, в фоне не просит", async () => {
  const lock = new ScreenLock();
  lock.set(true);
  await settle();
  await hide();
  await settle();
  expect(request).toHaveBeenCalledTimes(1);
  setVisible(true);
  await settle();
  expect(held()).toBe(1);
  lock.set(false);
  await settle();
  await hide();
  setVisible(true);
  await settle();
  expect(request).toHaveBeenCalledTimes(2);
});

it("разрешение пришло, когда уже не нужно: сразу отпускает", async () => {
  const lock = new ScreenLock();
  lock.set(true);
  lock.set(false);
  await settle();
  expect(held()).toBe(0);
});

it("отказ и отсутствие поддержки не мешают, после возврата пробует снова", async () => {
  request.mockRejectedValueOnce(new DOMException("", "NotAllowedError"));
  const lock = new ScreenLock();
  lock.set(true);
  await settle();
  expect(held()).toBe(0);
  setVisible(true);
  await settle();
  expect(held()).toBe(1);
  Reflect.deleteProperty(navigator, "wakeLock");
  expect(() => new ScreenLock().set(true)).not.toThrow();
});
