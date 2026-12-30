import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import type { ServerMessage, User, WsErrorCode } from "../api/types";
import { GameClient } from "../game/client";
import { ClientContext } from "../game/context";
import { FakeSocket, respond } from "../test/FakeSocket";
import { game, user } from "../test/fixtures";

type Hello = Extract<ServerMessage, { type: "hello" }>["payload"];
type Reply = [status: number, body: unknown];
const CODE = "abc123def456";
const LINK = `${location.origin}/i/${CODE}`;
const invite = { code: CODE, expires_in_ms: 1_800_000 };
const fail = (status: number, code: string): Reply => [status, { error: { code, message: code } }];
const calls = (nickname: string, online = true): Reply => [200, { invite: { nickname, online } }];

let session: User | null;
let lookups: string[];
let lookup: Reply;

beforeEach(() => {
  vi.useFakeTimers();
  FakeSocket.install();
  vi.stubGlobal("scrollTo", vi.fn());
  session = null;
  lookups = [];
  lookup = calls("Марина");
  vi.stubGlobal("fetch", async (path: string) => {
    const route = path.replace("/api/v1", "");
    if (route.startsWith("/invites/")) {
      lookups.push(route);
      return respond(...lookup);
    }
    if (route === "/auth/guest") session = user();
    return session ? respond(200, { user: session }) : respond(...fail(401, "unauthorized"));
  });
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  Reflect.deleteProperty(navigator, "clipboard");
  Reflect.deleteProperty(navigator, "share");
});

const wait = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));
const receive = (message: ServerMessage) => act(async () => FakeSocket.last.receive(message));
const hello = (extra: Partial<Hello> = {}) =>
  receive({
    type: "hello",
    payload: { user: user(), searching: false, game: null, last_result: null, invite: null, ...extra },
  });
const error = (code: WsErrorCode, message = "текст") =>
  receive({ type: "error", payload: { code, message } });
const button = (name: string) => screen.getByRole<HTMLButtonElement>("button", { name });
async function press(name: string) {
  fireEvent.click(button(name));
  await wait();
}
const title = () => screen.getByRole("heading", { level: 1 }).textContent;
const sent = () => FakeSocket.last.sent.map((message) => message.type);

async function open(path: string, extra?: Partial<Hello>) {
  const client = new GameClient("ws://test");
  render(
    <ClientContext value={client}>
      <MemoryRouter initialEntries={[path]}>
        <App />
      </MemoryRouter>
    </ClientContext>,
  );
  await act(() => client.init());
  if (session && extra) await hello(extra);
  await wait();
}

describe("создатель", () => {
  it("гость: сначала ник, потом ссылка", async () => {
    await open("/");
    await press("Играть с другом");
    expect(screen.getByRole("alert").textContent).toContain("от 2 до 20");
    fireEvent.change(screen.getByLabelText("Ник"), { target: { value: "Марина" } });
    await press("Играть с другом");
    expect(title()).toBe("Готовим ссылку");
    await hello();
    expect(sent()).toEqual(["create_invite"]);
    await receive({ type: "invite_created", payload: { invite } });
    expect(title()).toBe("Ждём друга");
    expect(screen.getByText(/Во время партии не сворачивайте игру/)).toBeTruthy();
    expect(screen.getByLabelText<HTMLInputElement>("Ссылка для друга").value).toBe(LINK);
  });

  it("Enter в поле ника по-прежнему ищет соперника", async () => {
    await open("/");
    const buttons = [...document.querySelectorAll("form button")].map((e) => e.textContent);
    expect(buttons).toEqual(["Найти соперника", "Играть с другом"]);
  });

  it("обновление страницы: ждёт hello и показывает ту же ссылку", async () => {
    session = user();
    await open("/invite");
    expect(title()).toBe("Подключаемся");
    await hello({ invite });
    expect(screen.getByLabelText<HTMLInputElement>("Ссылка для друга").value).toBe(LINK);
  });

  it("без приглашения страница ведёт на главную", async () => {
    session = user();
    await open("/invite", {});
    expect(title()).toBe("Киноигра для двоих");
  });

  it("копирует ссылку и говорит об этом", async () => {
    const writeText = vi.fn(async () => {});
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    session = user();
    await open("/invite", { invite });
    await press("Скопировать");
    expect(writeText).toHaveBeenCalledWith(LINK);
    expect(button("Скопировано")).toBeTruthy();
    await wait(3000);
    expect(button("Скопировать")).toBeTruthy();
  });

  it("буфер недоступен: просит скопировать вручную", async () => {
    session = user();
    await open("/invite", { invite });
    await press("Скопировать");
    expect(screen.getByRole("alert").textContent).toContain("вручную");
  });

  it("«Поделиться» только на телефоне, где оно есть", async () => {
    session = user();
    await open("/invite", { invite });
    expect(screen.queryByRole("button", { name: "Поделиться" })).toBeNull();
    cleanup();
    const share = vi.fn(async () => {
      throw new DOMException("", "AbortError"); // Человек закрыл окно: это не ошибка.
    });
    Object.defineProperty(navigator, "share", { value: share, configurable: true });
    vi.stubGlobal("matchMedia", () => ({ matches: true }));
    await open("/invite", { invite });
    await press("Поделиться");
    expect(share).toHaveBeenCalledWith(expect.objectContaining({ url: LINK }));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("отмена возвращает на главную", async () => {
    session = user();
    await open("/invite", { invite });
    await press("Отменить");
    expect(sent()).toEqual(["cancel_invite"]);
    expect(button("Отменяем…").disabled).toBe(true);
    await receive({ type: "invite_cancelled", payload: { reason: "cancelled" } });
    expect(title()).toBe("Киноигра для двоих");
  });

  it("истекла: сказано почему, можно сделать новую", async () => {
    session = user();
    await open("/invite", { invite });
    await receive({ type: "invite_cancelled", payload: { reason: "expired" } });
    expect(title()).toBe("Ссылка больше не действует");
    await press("Новая ссылка");
    expect(sent()).toEqual(["create_invite"]);
  });

  it("на других страницах об ожидании напоминает полоса", async () => {
    session = user();
    await open("/", { invite });
    fireEvent.click(screen.getByRole("link", { name: "Открыть ссылку" }));
    await wait();
    expect(title()).toBe("Ждём друга");
  });

  it("друг вошёл: открывается игра", async () => {
    session = user();
    await open("/invite", { invite });
    await receive({ type: "game_started", payload: { game: game() } });
    expect(title()).toBe("Ваш ход");
  });
});

describe("друг", () => {
  it("гость: видит, кто зовёт, и сам начинает игру", async () => {
    await open(`/i/${CODE.toUpperCase()}`);
    expect(lookups).toEqual([`/invites/${CODE}`]);
    expect(title()).toBe("Марина зовёт сыграть");
    expect(screen.getByText(/Во время партии не сворачивайте игру/)).toBeTruthy();
    expect(FakeSocket.all).toHaveLength(0);
    await press("Играть");
    expect(screen.getByRole("alert").textContent).toContain("от 2 до 20");
    fireEvent.change(screen.getByLabelText("Ник"), { target: { value: "Северин" } });
    await press("Играть");
    await hello();
    expect(FakeSocket.last.sent).toEqual([{ type: "join_invite", payload: { code: CODE } }]);
    expect(button("Входим…").disabled).toBe(true);
    await receive({ type: "game_started", payload: { game: game() } });
    expect(title()).toBe("Ваш ход");
  });

  it("вошедший: открытие ссылки ничего не занимает, играет по кнопке", async () => {
    session = user();
    await open(`/i/${CODE}`, {});
    expect(sent()).toEqual([]);
    expect(screen.queryByRole("textbox")).toBeNull();
    await press("Играть");
    expect(sent()).toEqual(["join_invite"]);
  });

  it.each([
    [404, "invite_not_found", "Ссылка больше не действует", "Найти соперника"],
    [429, "rate_limited", "Слишком много попыток", "Повторить"],
    [500, "internal", "Не удалось открыть приглашение", "Повторить"],
  ])("проверка ссылки %i %s", async (status, code, heading, action) => {
    session = user();
    lookup = fail(status, code);
    await open(`/i/${CODE}`, {});
    expect(title()).toBe(heading);
    expect(button(action)).toBeTruthy();
    if (action === "Повторить") {
      lookup = calls("Марина");
      await press("Повторить");
      expect(title()).toBe("Марина зовёт сыграть");
    }
  });

  it("гость без сессии с мёртвой ссылкой уходит на главную", async () => {
    lookup = fail(404, "invite_not_found");
    await open(`/i/${CODE}`);
    fireEvent.click(screen.getByRole("link", { name: "На главную" }));
    await wait();
    expect(title()).toBe("Киноигра для двоих");
  });

  it("создатель без связи: можно проверить снова", async () => {
    session = user();
    lookup = calls("Марина", false);
    await open(`/i/${CODE}`, {});
    expect(title()).toBe("Марина сейчас без связи");
    lookup = calls("Марина");
    await press("Проверить снова");
    expect(title()).toBe("Марина зовёт сыграть");
  });

  it.each([
    ["invite_not_found", "Ссылка больше не действует", "Найти соперника"],
    ["invite_busy", "По ссылке уже кто-то входит", "Повторить"],
    ["invite_away", "Марина сейчас без связи", "Проверить снова"],
    ["rate_limited", "Слишком много попыток", "Повторить"],
    ["no_game", "Игра не началась", "Повторить"],
  ] as const)("отказ при входе: %s", async (code, heading, action) => {
    session = user();
    await open(`/i/${CODE}`, {});
    await press("Играть");
    await error(code);
    expect(title()).toBe(heading);
    expect(button(action)).toBeTruthy();
  });

  it("«Повторить» после занятой ссылки входит снова", async () => {
    session = user();
    await open(`/i/${CODE}`, {});
    await press("Играть");
    await error("invite_busy");
    await press("Повторить");
    expect(sent()).toEqual(["join_invite", "join_invite"]);
  });

  it("своя ссылка: ведёт к ожиданию", async () => {
    session = user();
    await open(`/i/${CODE}`, { invite });
    expect(title()).toBe("Это ваша ссылка");
    fireEvent.click(screen.getByRole("link", { name: "К приглашению" }));
    await wait();
    expect(title()).toBe("Ждём друга");
  });

  it("идёт поиск: предупреждает, что он остановится", async () => {
    session = user();
    await open(`/i/${CODE}`, { searching: true });
    expect(screen.getByText(/Поиск соперника остановится/)).toBeTruthy();
  });

  it("уже в игре: открывается она, а не приглашение", async () => {
    session = user();
    await open(`/i/${CODE}`, { game: game() });
    expect(title()).toBe("Ваш ход");
    expect(sent()).toEqual([]);
  });
});
