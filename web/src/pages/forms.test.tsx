import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import type { User } from "../api/types";
import { GameClient } from "../game/client";
import { ClientContext } from "../game/context";
import { FakeSocket, respond } from "../test/FakeSocket";
import { game, user } from "../test/fixtures";

type Reply = [status: number, body: unknown];
let session: User | null;
let replies: Record<string, Reply>;
let calls: { route: string; body: unknown }[];

const fail = (status: number, code: string): Reply => [status, { error: { code, message: code } }];
const account = user({ is_guest: false, email: "a@b.ru", nickname: "Зритель", wins: 2, losses: 1 });

beforeEach(() => {
  vi.useFakeTimers();
  FakeSocket.install();
  vi.stubGlobal("scrollTo", vi.fn());
  session = null;
  replies = {};
  calls = [];
  vi.stubGlobal("fetch", async (path: string, init: RequestInit) => {
    const route = `${init.method} ${path.replace("/api/v1", "")}`;
    if (route === "GET /me") {
      return session ? respond(200, { user: session }) : respond(...fail(401, "unauthorized"));
    }
    calls.push({ route, body: init.body ? JSON.parse(String(init.body)) : undefined });
    const [status, body] = replies[route] ?? fail(500, "internal");
    return status === 204 ? new Response(null, { status }) : respond(status, body);
  });
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const wait = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));
const fill = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
const button = (name: string | RegExp) => screen.getByRole<HTMLButtonElement>("button", { name });
async function press(name: string) {
  fireEvent.click(button(name));
  await wait();
}
const title = () => screen.getByRole("heading", { level: 1 }).textContent;

let address = "";
function Address() {
  const { pathname, search, hash } = useLocation();
  address = pathname + search + hash;
  return null;
}

type Entry = string | { pathname: string; state: unknown };
async function open(entry: Entry) {
  const client = new GameClient("ws://test");
  render(
    <ClientContext value={client}>
      <MemoryRouter initialEntries={[entry]}>
        <App />
        <Address />
      </MemoryRouter>
    </ClientContext>,
  );
  await act(() => client.init());
  return client;
}
const verifyPage = { pathname: "/verify", state: { email: "a@b.ru" } };

describe("регистрация", () => {
  it("не отправляет неверные данные и объясняет каждое поле", async () => {
    await open("/register");
    fill("Почта", "не почта");
    fill("Ник", "Я");
    fill("Пароль", "1234567");
    await press("Получить код");
    expect(calls).toEqual([]);
    expect(screen.getAllByRole("alert").map((e) => e.textContent)).toEqual([
      "Проверьте адрес почты.",
      "Ник должен быть от 2 до 20 символов.",
      "Пароль слишком короткий: нужно хотя бы 8 символов.",
    ]);
  });

  it("отправляет данные и ведёт к коду", async () => {
    replies["POST /auth/register"] = [202, { email: "a@b.ru" }];
    await open("/register");
    fill("Почта", " a@b.ru ");
    fill("Ник", " Зритель ");
    fill("Пароль", "секретный");
    await press("Получить код");
    expect(calls).toEqual([
      {
        route: "POST /auth/register",
        body: { email: "a@b.ru", nickname: "Зритель", password: "секретный" },
      },
    ]);
    expect(title()).toBe("Введите код из письма");
    expect(screen.getByText(/Отправили 6 цифр на a@b\.ru/)).toBeTruthy();
  });

  it.each([
    [409, "email_taken", "Почта", /уже есть/],
    [409, "nickname_taken", "Ник", /занят/],
  ])("%i %s показана у своего поля", async (status, code, label, text) => {
    replies["POST /auth/register"] = fail(status, code);
    await open("/register");
    fill("Почта", "a@b.ru");
    fill("Ник", "Зритель");
    fill("Пароль", "секретный");
    await press("Получить код");
    expect(screen.getByRole("alert").textContent).toMatch(text);
    expect(screen.getByLabelText(label).getAttribute("aria-invalid")).toBe("true");
  });

  it("гостю подставлен его ник; сбой почты виден, форма не сбрасывается", async () => {
    session = user({ nickname: "Гость7" });
    replies["POST /auth/register"] = fail(503, "email_unavailable");
    await open("/register");
    expect(screen.getByLabelText<HTMLInputElement>("Ник").value).toBe("Гость7");
    fill("Почта", "a@b.ru");
    fill("Пароль", "секретный");
    await press("Получить код");
    expect(screen.getByRole("alert").textContent).toContain("Письмо не отправлено");
    expect(screen.getByLabelText<HTMLInputElement>("Пароль").value).toBe("секретный");
  });
});

it.each([
  [429, "rate_limited", "до 12 минут"],
  [503, "email_unavailable", "Письмо не отправлено"],
])("%i %s: одинаково понятно при регистрации и повторной отправке", async (status, code, text) => {
  replies["POST /auth/register"] = replies["POST /auth/resend"] = fail(status, code);
  await open("/register");
  fill("Почта", "a@b.ru");
  fill("Ник", "Зритель");
  fill("Пароль", "секретный");
  await press("Получить код");
  expect(screen.getByRole("alert").textContent).toContain(text);
  cleanup();
  await open("/verify");
  fill("Почта", "a@b.ru");
  await press("Отправить новый код");
  expect(screen.getByRole("alert").textContent).toContain(text);
  expect(button("Отправить новый код").disabled).toBe(false);
});

describe("код из письма", () => {
  it("верный код входит в аккаунт и открывает соединение", async () => {
    replies["POST /auth/verify"] = [200, { user: account }];
    await open(verifyPage);
    fill("Код", "12 34-56");
    await press("Подтвердить почту");
    expect(calls).toEqual([
      { route: "POST /auth/verify", body: { email: "a@b.ru", code: "123456" } },
    ]);
    expect(button("Найти соперника")).toBeTruthy();
    expect(screen.getByRole("link", { name: "Зритель, рейтинг 1000" })).toBeTruthy();
    expect(FakeSocket.all).toHaveLength(1);
  });

  it("неполный код не отправляется, неверный объясняется", async () => {
    replies["POST /auth/verify"] = fail(400, "code_invalid");
    await open(verifyPage);
    fill("Код", "123");
    await press("Подтвердить почту");
    expect(calls).toEqual([]);
    expect(screen.getByText("В коде 6 цифр.")).toBeTruthy();
    fill("Код", "123456");
    await press("Подтвердить почту");
    expect(screen.getByRole("alert").textContent).toContain("Код не подошёл");
    expect(screen.getByRole("alert").textContent).toContain("в том же браузере");
  });

  it("повторная отправка: после паузы, только с почтой, без пароля", async () => {
    replies["POST /auth/resend"] = [202, { email: "a@b.ru" }];
    await open(verifyPage);
    expect(button(/через 30 с/).disabled).toBe(true);
    for (let second = 0; second < 30; second++) await wait(1000);
    await press("Отправить новый код");
    expect(calls).toEqual([{ route: "POST /auth/resend", body: { email: "a@b.ru" } }]);
    expect(screen.getByText(/новый код уже отправлен.*в этом браузере/)).toBeTruthy();
    expect(button(/через 30 с/).disabled).toBe(true);
  });

  it("открыта напрямую: почту можно ввести, частые запросы объясняются", async () => {
    replies["POST /auth/resend"] = fail(429, "rate_limited");
    await open("/verify");
    await press("Отправить новый код");
    expect(calls).toEqual([]);
    fill("Почта", "a@b.ru");
    await press("Отправить новый код");
    expect(calls).toHaveLength(1);
    expect(screen.getByRole("alert").textContent).toContain("до 12 минут");
  });
});

describe("вход", () => {
  it("входит и ведёт на главную", async () => {
    replies["POST /auth/login"] = [200, { user: account }];
    await open("/login");
    fill("Почта", "a@b.ru");
    fill("Пароль", "секретный");
    await press("Войти");
    expect(calls).toEqual([
      { route: "POST /auth/login", body: { email: "a@b.ru", password: "секретный" } },
    ]);
    expect(button("Найти соперника")).toBeTruthy();
  });

  it("неверный пароль: причина видна, почта остаётся", async () => {
    replies["POST /auth/login"] = fail(401, "invalid_credentials");
    await open("/login");
    fill("Почта", "a@b.ru");
    fill("Пароль", "не тот");
    await press("Войти");
    expect(screen.getByRole("alert").textContent).toBe("Почта или пароль не подошли.");
    expect(screen.getByLabelText<HTMLInputElement>("Почта").value).toBe("a@b.ru");
  });

  it("во время игры вход закрыт", async () => {
    session = user();
    await open("/login");
    await act(async () =>
      FakeSocket.last.receive({
        type: "hello",
        payload: { user: user(), searching: false, game: game(), last_result: null, invite: null },
      }),
    );
    // Во время игры шапка занята игроками: уходим на главную, входим оттуда.
    fireEvent.click(screen.getByRole("link", { name: /^Киногик/ }));
    await wait();
    fireEvent.click(screen.getByRole("link", { name: "Войти" }));
    await wait();
    expect(title()).toBe("Сначала закончите игру");
  });
});

describe("профиль", () => {
  beforeEach(() => {
    session = account;
  });

  it("показывает счёт и меняет ник", async () => {
    replies["PATCH /me"] = [200, { user: { ...account, nickname: "Киноман" } }];
    await open("/profile");
    expect(screen.getAllByRole("definition").map((e) => e.textContent)).toEqual(["1000", "2", "1"]);
    expect(button("Сохранить").disabled).toBe(true);
    fill("Ник", " Киноман ");
    await press("Сохранить");
    expect(calls).toEqual([{ route: "PATCH /me", body: { nickname: "Киноман" } }]);
    expect(title()).toBe("Киноман");
    expect(screen.getByText("Ник сохранён.")).toBeTruthy();
  });

  it("занятый ник: прежний остаётся", async () => {
    replies["PATCH /me"] = fail(409, "nickname_taken");
    await open("/profile");
    fill("Ник", "Киноман");
    await press("Сохранить");
    expect(screen.getByRole("alert").textContent).toContain("занят");
    expect(title()).toBe("Зритель");
  });

  it("выход завершает сессию, при сбое оставляет в аккаунте", async () => {
    await open("/profile");
    await press("Выйти");
    expect(screen.getByRole("alert").textContent).toContain("ошибка");
    expect(title()).toBe("Зритель");
    replies["POST /auth/logout"] = [204, null];
    await press("Выйти");
    expect(screen.getByLabelText("Ник")).toBeTruthy();
    expect(FakeSocket.last.readyState).toBe(3);
  });

  it("гость выходит только с подтверждением", async () => {
    session = user();
    replies["POST /auth/logout"] = [204, null];
    await open("/profile");
    await press("Выйти");
    expect(calls).toEqual([]);
    await press("Да, выйти");
    expect(calls).toEqual([{ route: "POST /auth/logout", body: undefined }]);
  });
});

describe("сброс пароля", () => {
  const TOKEN = "tok_En-123";
  const resetPage = `/reset-password#token=${TOKEN}`;

  it("от входа до письма; ответ не выдаёт, есть ли аккаунт", async () => {
    replies["POST /auth/password/forgot"] = [202, { email: "a@b.ru" }];
    await open("/login");
    fill("Почта", "a@b.ru");
    fireEvent.click(screen.getByRole("link", { name: "Забыли пароль?" }));
    await wait();
    expect(screen.getByLabelText<HTMLInputElement>("Почта").value).toBe("a@b.ru");
    await press("Прислать ссылку");
    expect(calls).toEqual([{ route: "POST /auth/password/forgot", body: { email: "a@b.ru" } }]);
    expect(title()).toBe("Проверьте почту");
    expect(screen.getByText(/Если аккаунт .*a@b\.ru.* есть.*спам.*30 минут/)).toBeTruthy();
  });

  it.each([
    [429, "rate_limited", "Слишком много"],
    [503, "email_unavailable", "Письмо не отправлено"],
  ])("запрос: %i %s", async (status, code, text) => {
    replies["POST /auth/password/forgot"] = fail(status, code);
    await open("/forgot-password");
    await press("Прислать ссылку");
    expect(calls).toEqual([]);
    fill("Почта", "a@b.ru");
    await press("Прислать ссылку");
    expect(screen.getByRole("alert").textContent).toContain(text);
  });

  it("токен сразу уходит из адреса, новый пароль входит в аккаунт", async () => {
    replies["POST /auth/password/reset"] = [200, { user: account }];
    await open(resetPage);
    expect(address).toBe("/reset-password");
    expect(JSON.stringify(history.state)).not.toContain(TOKEN);
    fill("Новый пароль", "1234567");
    await press("Сохранить пароль");
    expect(calls).toEqual([]);
    fill("Новый пароль", "секретный");
    await press("Сохранить пароль");
    expect(calls).toEqual([
      { route: "POST /auth/password/reset", body: { token: TOKEN, password: "секретный" } },
    ]);
    expect(button("Найти соперника")).toBeTruthy();
    expect(screen.getByRole("link", { name: "Зритель, рейтинг 1000" })).toBeTruthy();
    expect(FakeSocket.all).toHaveLength(1);
  });

  it("вошедший в аккаунт тоже может сменить пароль по ссылке", async () => {
    session = account;
    await open(resetPage);
    expect(title()).toBe("Придумайте новый пароль");
  });

  it("плохая ссылка: предлагает запросить новую", async () => {
    replies["POST /auth/password/reset"] = fail(400, "reset_invalid");
    await open(resetPage);
    fill("Новый пароль", "секретный");
    await press("Сохранить пароль");
    expect(title()).toBe("Ссылка не подошла");
    fireEvent.click(screen.getByRole("link", { name: "Запросить новую" }));
    await wait();
    expect(title()).toBe("Восстановите пароль");
  });

  it("без токена форма не показывается", async () => {
    await open("/reset-password");
    expect(title()).toBe("Ссылка не подошла");
  });
});

describe("возврат к приглашению после входа", () => {
  const INVITE = "/i/abc123def456";
  const link = async (name: string | RegExp) => {
    fireEvent.click(screen.getByRole("link", { name }));
    await wait();
  };
  beforeEach(() => {
    replies["GET /invites/abc123def456"] = [200, { invite: { nickname: "Марина", online: true } }];
    replies["POST /auth/login"] = [200, { user: account }];
  });
  const signIn = async () => {
    fill("Почта", "a@b.ru");
    fill("Пароль", "секретный");
    await press("Войти");
  };
  const returned = () => {
    expect(address).toBe(INVITE);
    expect(title()).toBe("Марина зовёт сыграть");
    expect(FakeSocket.last.sent).toEqual([]); // Вступление только по нажатию.
  };

  it("вход", async () => {
    await open(INVITE);
    await link("Войти");
    await signIn();
    returned();
  });

  it("гость идёт через профиль", async () => {
    session = user();
    await open(INVITE);
    await link("Я, рейтинг 1000");
    fireEvent.click(screen.getAllByRole("link", { name: "Войти" }).at(-1)!);
    await wait();
    await signIn();
    returned();
  });

  it("регистрация с кодом", async () => {
    replies["POST /auth/register"] = [202, { email: "a@b.ru" }];
    replies["POST /auth/verify"] = [200, { user: account }];
    await open(INVITE);
    await link("Войти");
    await link("Создайте");
    fill("Почта", "a@b.ru");
    fill("Ник", "Зритель");
    fill("Пароль", "секретный");
    await press("Получить код");
    fill("Код", "123456");
    await press("Подтвердить почту");
    returned();
  });

  it("сброс пароля: ссылка из письма открыта в новой вкладке", async () => {
    replies["POST /auth/password/reset"] = [200, { user: account }];
    await open(INVITE);
    await link("Войти");
    await link("Забыли пароль?");
    cleanup();
    await open("/reset-password#token=tok");
    fill("Новый пароль", "секретный");
    await press("Сохранить пароль");
    returned();
  });

  it("передумал и ушёл на главную: следующий вход ведёт на главную", async () => {
    await open(INVITE);
    await link("Войти");
    await link(/^Киногик/);
    await link("Войти");
    await signIn();
    expect(address).toBe("/");
  });

  it("устаревшее приглашение не возвращает", async () => {
    await open(INVITE);
    await link("Войти");
    await wait(31 * 60_000);
    await signIn();
    expect(address).toBe("/");
  });

  it.each(["https://evil.example", "//evil.example", "/profile", "abc123def456/../../profile", "{}"])(
    "чужой адрес в хранилище не годится: %s",
    async (value) => {
      await open("/login");
      localStorage.setItem("return_invite", JSON.stringify({ code: value, at: Date.now() }));
      await signIn();
      expect(address).toBe("/");
      cleanup();
      session = null;
      await open("/login");
      localStorage.setItem("return_invite", value);
      await signIn();
      expect(address).toBe("/");
    },
  );
});
