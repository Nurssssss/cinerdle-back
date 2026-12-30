import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ServerMessage, WsErrorCode } from "../api/types";
import { FakeSocket, respond } from "../test/FakeSocket";
import { game, user } from "../test/fixtures";
import { GameClient } from "./client";

type Hello = Extract<ServerMessage, { type: "hello" }>["payload"];
const CODE = "abc123def456";
const invite = { code: CODE, expires_in_ms: 1_800_000 };

const receive = (message: ServerMessage) => FakeSocket.last.receive(message);
const hello = (extra: Partial<Hello> = {}) =>
  receive({
    type: "hello",
    payload: { user: user(), searching: false, game: null, last_result: null, invite: null, ...extra },
  });
const created = () => receive({ type: "invite_created", payload: { invite } });
const cancelled = (reason: "cancelled" | "expired") =>
  receive({ type: "invite_cancelled", payload: { reason } });
const started = () => receive({ type: "game_started", payload: { game: game() } });
const error = (code: WsErrorCode, message = "") =>
  receive({ type: "error", payload: { code, message } });
const sent = () => FakeSocket.last.sent.map((message) => message.type);

beforeEach(() => {
  vi.useFakeTimers();
  vi.spyOn(Math, "random").mockReturnValue(0);
  FakeSocket.install();
  vi.stubGlobal("fetch", async () => respond(200, { user: user() }));
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function online(extra: Partial<Hello> = {}) {
  const client = new GameClient("ws://test");
  await client.init();
  hello(extra);
  return client;
}

describe("своё приглашение", () => {
  it("создаётся и заканчивается игрой", async () => {
    const client = await online();
    client.createInvite();
    expect(client.getState().invite).toEqual({ status: "creating", code: null });
    expect(sent()).toEqual(["create_invite"]);
    created();
    expect(client.getState().invite).toEqual({ status: "open", code: CODE });
    started();
    expect(client.getState()).toMatchObject({ invite: null, phase: { name: "playing" } });
  });

  it("без связи запрос уходит после hello", async () => {
    const client = await online();
    FakeSocket.last.fail();
    client.createInvite();
    await vi.advanceTimersByTimeAsync(500);
    hello();
    expect(sent()).toEqual(["create_invite"]);
  });

  it("переживает обновление страницы и обрыв", async () => {
    const client = await online({ invite });
    expect(client.getState().invite).toEqual({ status: "open", code: CODE });
    FakeSocket.last.fail();
    expect(client.getState().invite).toEqual({ status: "open", code: CODE });
    await vi.advanceTimersByTimeAsync(500);
    hello({ invite });
    expect(client.getState().invite).toEqual({ status: "open", code: CODE });
    expect(sent()).toEqual([]);
  });

  it("пропало за время обрыва или истекло: это видно", async () => {
    const client = await online({ invite });
    FakeSocket.last.fail();
    await vi.advanceTimersByTimeAsync(500);
    hello();
    expect(client.getState().invite).toEqual({ status: "expired", code: null });
    client.createInvite();
    created();
    cancelled("expired");
    expect(client.getState().invite).toEqual({ status: "expired", code: null });
  });

  it("отмена ждёт ответа, а без связи уходит после hello", async () => {
    const client = await online({ invite });
    client.cancelInvite();
    expect(client.getState().invite?.status).toBe("cancelling");
    cancelled("cancelled");
    expect(client.getState().invite).toBeNull();

    client.createInvite();
    created();
    FakeSocket.last.fail();
    client.cancelInvite();
    await vi.advanceTimersByTimeAsync(500);
    hello({ invite });
    expect(sent()).toEqual(["cancel_invite"]);
    expect(client.getState().invite?.status).toBe("cancelling");
  });

  it("поиск и приглашение вытесняют друг друга", async () => {
    const client = await online({ invite });
    client.startSearch();
    expect(client.getState()).toMatchObject({ invite: null, phase: { name: "searching" } });
    client.createInvite();
    expect(client.getState()).toMatchObject({ invite: { status: "creating" }, phase: { name: "idle" } });
    // Запоздавший ответ на прошлую отмену не сбивает новое приглашение.
    cancelled("cancelled");
    expect(client.getState().invite?.status).toBe("creating");
  });

  it("молчащее соединение замечает и меняет", async () => {
    const client = await online();
    client.createInvite();
    created();
    await vi.advanceTimersByTimeAsync(20_000);
    expect(sent()).toEqual(["create_invite", "create_invite"]);
    created();
    await vi.advanceTimersByTimeAsync(28_000);
    expect(FakeSocket.all).toHaveLength(2);
  });

  it("отказ сервера: ожидания нет, причина видна", async () => {
    const client = await online();
    client.createInvite();
    error("rate_limited");
    expect(client.getState().invite).toBeNull();
    expect(client.getState().notice?.text).toContain("Слишком много");
  });

  it("друг вошёл, но игра не началась: приглашение остаётся", async () => {
    const client = await online({ invite });
    error("no_game", "Игра не началась.");
    expect(client.getState()).toMatchObject({
      invite: { status: "open" },
      notice: { text: "Игра не началась." },
    });
  });
});

describe("вход по приглашению", () => {
  it("отправляет код и начинает игру", async () => {
    const client = await online();
    client.joinInvite(CODE);
    expect(FakeSocket.last.sent).toEqual([{ type: "join_invite", payload: { code: CODE } }]);
    expect(client.getState().join).toEqual({ code: CODE, error: null });
    started();
    expect(client.getState()).toMatchObject({ join: null, phase: { name: "playing" } });
  });

  it("до hello ждёт, после обрыва повторяет", async () => {
    const client = new GameClient("ws://test");
    await client.init();
    client.joinInvite(CODE);
    expect(sent()).toEqual([]);
    hello();
    expect(sent()).toEqual(["join_invite"]);
    FakeSocket.last.fail();
    await vi.advanceTimersByTimeAsync(500);
    hello({ game: game() });
    expect(sent()).toEqual([]);
    expect(client.getState().join).toBeNull();
  });

  it.each([
    "invite_not_found",
    "invite_busy",
    "invite_away",
    "own_invite",
    "rate_limited",
    "no_game",
  ] as const)("%s: отказ показан на месте, поиск не сбит", async (code) => {
    const client = await online({ searching: true });
    client.joinInvite(CODE);
    error(code, "текст");
    expect(client.getState()).toMatchObject({
      join: { code: CODE, error: code },
      phase: { name: "searching" },
      notice: null,
    });
  });

  it("already_in_game: сервер покажет игру", async () => {
    const client = await online();
    client.joinInvite(CODE);
    error("already_in_game");
    expect(FakeSocket.all).toHaveLength(2);
    hello({ game: game() });
    expect(client.getState()).toMatchObject({ join: null, phase: { name: "playing" } });
  });

  it("ушёл со страницы до связи: вход не отправляется", async () => {
    const client = new GameClient("ws://test");
    await client.init();
    client.joinInvite(CODE);
    client.forgetJoin();
    hello();
    expect(sent()).toEqual([]);
  });

  it("нет ответа: соединение меняется, вход повторяется", async () => {
    const client = await online();
    client.joinInvite(CODE);
    await vi.advanceTimersByTimeAsync(15_000);
    expect(FakeSocket.all).toHaveLength(2);
    hello();
    expect(sent()).toEqual(["join_invite"]);
  });
});
