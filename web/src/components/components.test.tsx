import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import type { Game, GameResult, Movie, ServerMessage, User } from "../api/types";
import { setCatalog } from "../game/catalog";
import { GameClient } from "../game/client";
import { ClientContext } from "../game/context";
import { FakeSocket, respond } from "../test/FakeSocket";
import { game, move, movie, user } from "../test/fixtures";
import { resetPage, setVisible } from "../test/page";
import { Timer } from "./Timer";

const searches: { query: string; signal: AbortSignal; reply: (movies: Movie[]) => void }[] = [];
let me: User | null;

beforeEach(() => {
  vi.useFakeTimers();
  FakeSocket.install();
  vi.stubGlobal("scrollTo", vi.fn());
  searches.length = 0;
  me = user();
  vi.stubGlobal("fetch", (path: string, init: RequestInit) => {
    const url = new URL(path, "http://test");
    if (url.pathname.endsWith("/movies/search")) {
      return new Promise<Response>((resolve, reject) => {
        init.signal!.addEventListener("abort", () => reject(new DOMException("", "AbortError")));
        searches.push({
          query: url.searchParams.get("q")!,
          signal: init.signal!,
          reply: (movies) => resolve(respond(200, { movies })),
        });
      });
    }
    if (url.pathname.endsWith("/auth/guest")) me = user();
    return Promise.resolve(
      me
        ? respond(200, { user: me })
        : respond(401, { error: { code: "unauthorized", message: "" } }),
    );
  });
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

async function open(
  path: string,
  current: Game | null = null,
  last_result: GameResult | null = null,
) {
  const client = new GameClient("ws://test");
  render(
    <ClientContext value={client}>
      <MemoryRouter initialEntries={[path]}>
        <App />
      </MemoryRouter>
    </ClientContext>,
  );
  await act(() => client.init());
  if (me) {
    await act(async () =>
      FakeSocket.last.receive({
        type: "hello",
        payload: { user: me!, searching: false, game: current, last_result, invite: null },
      }),
    );
  }
  return client;
}
const field = () => screen.getByRole<HTMLInputElement>("combobox");
const type = (value: string) => fireEvent.change(field(), { target: { value } });
const key = (name: string) => fireEvent.keyDown(field(), { key: name });
const answer = (movies: Movie[]) => act(async () => searches.at(-1)!.reply(movies));
const active = () => screen.getByRole("option", { selected: true }).textContent;

const tile = (name: string) =>
  screen.getByRole("button", { name: (label) => label.startsWith(`${name},`) });
const off = (name: string) => tile(name).getAttribute("aria-disabled") === "true";
const receive = (message: ServerMessage) => act(async () => FakeSocket.last.receive(message));
const sent = () => FakeSocket.last.sent.map((message) => message.type);

describe("таймер", () => {
  it("считает вниз, предупреждает и останавливается на нуле", async () => {
    const { container } = render(
      <Timer deadline={performance.now() + 30_000} duration={30_000} mine who="Ваш ход" />,
    );
    const value = () => screen.getByRole("timer").textContent;
    expect(value()).toBe("30");
    await wait(18_500);
    expect(value()).toBe("12");
    expect(container.querySelector("[data-low]")).toBeNull();
    await wait(2_000);
    expect(value()).toBe("10");
    expect(container.querySelector("[data-low]")).not.toBeNull();
    await wait(60_000);
    expect(value()).toBe("0");
    expect(screen.getByText(/ждём решение сервера/)).toBeTruthy();
  });

  it("не зависит от перевода системных часов", async () => {
    render(<Timer deadline={performance.now() + 30_000} duration={30_000} mine who="Ваш ход" />);
    vi.setSystemTime(Date.now() + 3_600_000);
    await wait(1_000);
    expect(screen.getByRole("timer").textContent).toBe("29");
  });
});

describe("автодополнение", () => {
  it("известный фильм виден сразу, без сервера; ответ сервера только дополняет", async () => {
    setCatalog([[50, "Матрица", "The Matrix", 1999, ""]]);
    try {
      await open("/game", game());
      type("матр");
      expect(active()).toContain("Матрица");
      expect(searches).toHaveLength(0);
      await wait(300);
      await answer([movie(51, { title: "Матрица 2" }), movie(50, { title: "Матрица" })]);
      const names = screen.getAllByRole("option").map((option) => option.textContent);
      expect(names).toHaveLength(2);
      expect(names[0]).toContain("Матрица");
      expect(names[1]).toContain("Матрица 2");
    } finally {
      setCatalog([]);
    }
  });

  it("ждёт паузу, не ищет по одной букве, отменяет устаревший запрос", async () => {
    await open("/game", game());
    type("М");
    await wait(1000);
    expect(searches).toHaveLength(0);
    type("Ма");
    await wait(100);
    type("Мат");
    await wait(250);
    expect(searches.map((s) => s.query)).toEqual(["Мат"]);
    type("Матр");
    expect(searches[0]!.signal.aborted).toBe(true);
    await wait(250);
    await answer([movie(5)]);
    expect(screen.getAllByRole("option")).toHaveLength(1);
    expect(screen.getByRole("option").textContent).toContain("Movie 5, 2005");
  });

  it("стрелки обходят уже названные фильмы, Enter ходит", async () => {
    await open("/game", game());
    type("фильм");
    await wait(250);
    await answer([movie(1), movie(5), movie(6)]);
    expect(active()).toContain("Фильм 5");
    key("ArrowDown");
    expect(active()).toContain("Фильм 6");
    key("ArrowDown");
    expect(active()).toContain("Фильм 5");
    key("ArrowUp");
    key("Enter");
    expect(FakeSocket.last.sent).toEqual([{ type: "make_move", payload: { movie_id: 6 } }]);
  });

  it("Enter до ответа не выбирает фильм от прошлого запроса, Esc закрывает и чистит", async () => {
    await open("/game", game());
    type("фильм");
    await wait(250);
    await answer([movie(5)]);
    type("фильм 6");
    key("Enter");
    expect(FakeSocket.last.sent).toEqual([]);
    await wait(250);
    await answer([movie(6)]);
    key("Escape");
    expect(screen.queryAllByRole("option")).toHaveLength(0);
    expect(field().value).toBe("фильм 6");
    key("Escape");
    expect(field().value).toBe("");
  });

  it("пустой ответ объясняется", async () => {
    await open("/game", game());
    type("щщщ");
    await wait(250);
    await answer([]);
    expect(screen.getByText(/Ничего не нашлось/)).toBeTruthy();
  });
});

describe("экраны", () => {
  it("отказ виден сразу, поле готово к новой попытке, таймер идёт", async () => {
    await open("/game", game());
    type("фильм");
    await wait(250);
    await answer([movie(5)]);
    fireEvent.click(screen.getByRole("option"));
    expect(field().readOnly).toBe(true);
    await wait(2_000);
    await act(async () =>
      FakeSocket.last.receive({
        type: "move_rejected",
        payload: { reason: "not_connected", movie: movie(5), message: "" },
      }),
    );
    expect(field().placeholder).toBe("Не связан: «Фильм 5»");
    expect(screen.getByRole("alert").textContent).toBe("Не связан: «Фильм 5»");
    expect(field().getAttribute("aria-invalid")).toBe("true");
    expect(field().readOnly).toBe(false);
    expect(document.activeElement).toBe(field());
    expect(field().value).toBe("");
    type("д");
    expect(field().getAttribute("aria-invalid")).toBeNull();
    expect(Number(screen.getByRole("timer").textContent)).toBeLessThan(29);
  });

  it("на чужом ходу и без связи ходить нельзя", async () => {
    await open("/game", game());
    expect(field().disabled).toBe(false);
    await act(async () => FakeSocket.last.fail());
    expect(field().disabled).toBe(true);
    expect(screen.getByText(/Нет связи с сервером/)).toBeTruthy();
    cleanup();
    await open("/game", game({ current_turn_user_id: "rival" }));
    expect(field().disabled).toBe(true);
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe("Ходит Соперник");
  });

  it("сдаться можно только с подтверждением", async () => {
    await open("/game", game());
    fireEvent.click(screen.getByRole("button", { name: "Сдаться" }));
    expect(FakeSocket.last.sent).toEqual([]);
    expect(document.activeElement?.textContent).toBe("Играть дальше");
    fireEvent.click(screen.getByRole("button", { name: "Играть дальше" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Сдаться" }));
    fireEvent.click(screen.getByRole("button", { name: "Да, сдаться" }));
    expect(FakeSocket.last.sent.map((m) => m.type)).toEqual(["leave_game"]);
  });

  it("восстановленная игра открывается с любой страницы", async () => {
    await open("/", game());
    expect(screen.getByRole("timer")).toBeTruthy();
  });

  it("подсказка восстанавливается вместе с игрой, остаток берётся из игры", async () => {
    const persons = [{ id: 9, name: "Режиссёр Р", role: "director", profile_path: null, uses: 3 } as const];
    const players = game().players.map((p) => ({ ...p, hints_left: 0 })) as Game["players"];
    await open("/game", game({ players, hint: { movie_id: 1, persons } }));
    expect(screen.getByText("Режиссёр Р")).toBeTruthy();
    expect(tile("Подсказка").textContent).toContain("×0");
    expect(off("Подсказка")).toBe(true);
  });

  it.each(["/", "/game", "/profile"])("пропущенный итог открывается с %s", async (path) => {
    await open(path, null, { winner_id: "rival", reason: "timeout", game: game(), ratings: null });
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe("Вы проиграли");
    expect(document.querySelector(".confetti")).toBeNull();
    fireEvent.click(screen.getByRole("link", { name: /^Киногик/ }));
    await wait(0);
    expect(screen.getByRole("button", { name: "Найти соперника" })).toBeTruthy();
  });

  it("после итога можно ходить по сайту, назад к итогу не возвращает", async () => {
    await open("/", null, { winner_id: "me", reason: "timeout", game: game(), ratings: null });
    for (const link of [/^Киногик/, /^Я,/, "Играть", "Войти"]) {
      fireEvent.click(screen.getByRole("link", { name: link }));
      await wait(0);
      expect(screen.queryByText("Вы выиграли")).toBeNull();
    }
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe("Войдите в аккаунт");
  });

  it("игра закончилась, пока открыт профиль: итог показан", async () => {
    await open("/", game());
    fireEvent.click(screen.getByRole("link", { name: /^Киногик/ }));
    await wait(0);
    fireEvent.click(screen.getByRole("link", { name: "Я, рейтинг 1000" }));
    await wait(0);
    expect(screen.queryByRole("timer")).toBeNull();
    await act(async () =>
      FakeSocket.last.receive({
        type: "game_ended",
        payload: { winner_id: "me", reason: "timeout", game: game(), ratings: null },
      }),
    );
    await wait(0);
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe("Вы выиграли");
    expect(document.activeElement?.textContent).toBe("Вы выиграли");
    expect(document.querySelector(".confetti")).toBeTruthy();
  });

  it("после переподключения видно, что ход проверяется; отказ возвращает поле", async () => {
    await open("/game", game({ move_checking: true }));
    expect(screen.getByText("Проверяем ваш ход…")).toBeTruthy();
    expect(field().readOnly).toBe(true);
    const button = (name: RegExp) => screen.getByRole<HTMLButtonElement>("button", { name });
    for (const name of ["Подсказка", "+15 секунд", "Пропуск", "Блок"]) expect(off(name)).toBe(true);
    expect(button(/Сдаться/).disabled).toBe(false);
    await act(async () =>
      FakeSocket.last.receive({
        type: "move_rejected",
        payload: { reason: "not_connected", movie: movie(5), message: "" },
      }),
    );
    expect(screen.queryByText("Проверяем ваш ход…")).toBeNull();
    expect(field().readOnly).toBe(false);
    expect(document.activeElement).toBe(field());
    expect(off("Пропуск")).toBe(false);
  });

  it("сбой проверки после конца времени: игра отменена и в статистику не идёт", async () => {
    await open("/game", game());
    await act(async () => {
      FakeSocket.last.receive({
        type: "move_rejected",
        payload: { reason: "check_failed", movie: null, message: "" },
      });
      FakeSocket.last.receive({
        type: "game_ended",
        payload: { winner_id: null, reason: "cancelled", game: game(), ratings: null },
      });
    });
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe("Игра отменена");
    expect(screen.getByText(/из-за сбоя.*В статистику она не идёт/)).toBeTruthy();
  });

  it("профиль сразу после игры объясняет, что счёт ещё обновляется", async () => {
    await open("/game", game());
    await act(async () =>
      FakeSocket.last.receive({
        type: "game_ended",
        payload: { winner_id: "me", reason: "timeout", game: game(), ratings: null },
      }),
    );
    fireEvent.click(screen.getByRole("link", { name: "Я, рейтинг 1000" }));
    await wait(0);
    expect(screen.getByText(/Последняя игра ещё записывается/)).toBeTruthy();
    expect(screen.queryByText(/пока нет/)).toBeNull();
    me = user({ wins: 1 });
    await wait(2_000);
    expect(screen.queryByText(/Последняя игра ещё записывается/)).toBeNull();
    expect(screen.getAllByRole("definition")[1]!.textContent).toBe("1");
  });

  it("выбранный фильм сразу встаёт на место, а после отказа место снова свободно", async () => {
    await open("/game", game());
    const films = () => document.querySelectorAll(".film:not(.film--slot)").length;
    const before = films();
    const choose = async () => {
      fireEvent.change(field(), { target: { value: "Фильм" } });
      await wait(1_000);
      await act(async () => searches.at(-1)!.reply([movie(5)]));
      await act(async () => fireEvent.click(screen.getAllByRole("option")[0]!));
    };
    await choose();
    // Сервер ещё молчит.
    expect(films()).toBe(before + 1);
    expect(screen.queryByRole("timer")).toBeNull();
    const placed = document.querySelector(".film--trying");
    expect(placed).toBeTruthy();
    await act(async () =>
      FakeSocket.last.receive({
        type: "move_rejected",
        payload: { reason: "not_connected", movie: movie(5), message: "" },
      }),
    );
    expect(films()).toBe(before);
    expect(screen.getByRole("timer")).toBeTruthy();
    expect(document.querySelector(".refused")).toBeTruthy();

    await choose();
    const accepted = document.querySelector(".film--trying");
    const next = game();
    next.chain = [...next.chain, { ...next.chain.at(-1)!, movie: movie(5) }];
    next.current_turn_user_id = "rival";
    await act(async () => FakeSocket.last.receive({ type: "turn_update", payload: { event: "move", game: next } }));
    // Тот же элемент: постер не появляется второй раз.
    expect(films()).toBe(before + 1);
    expect(accepted!.isConnected).toBe(true);
    expect(accepted!.classList.contains("film--trying")).toBe(false);
  });

  it("найденная связь: роль в скобке, остальные общие слева, поле сразу работает", async () => {
    await open("/game", game({ current_turn_user_id: "rival" }));
    expect(screen.getByText("Соперник ходит первым. Следующий ход ваш.")).toBeTruthy();
    const people = [
      { id: 1, name: "Кристофер Нолан", role: "director", profile_path: null, uses: 3 },
      { id: 2, name: "Ханс Циммер", role: "composer", profile_path: null },
      { id: 3, name: "Майкл Кейн", role: "actor", profile_path: null },
    ] as const;
    const chain = [...game().chain, { ...move(5, "rival"), links: [...people] }];
    await act(async () =>
      FakeSocket.last.receive({ type: "turn_update", payload: { game: game({ chain }), event: "move" } }),
    );
    expect(document.querySelector(".tie__name")?.textContent).toBe("КНКристофер Нолан+2, а также Ханс Циммер, Майкл Кейнрежиссёр 3 из 4");
    expect(
      screen.getByText(
        "Соперник назвал «Фильм 5». Связь: Кристофер Нолан, режиссёр; Ханс Циммер, композитор; Майкл Кейн. Назовите фильм, где есть кто-то из «Фильм 5»: актёр, режиссёр или композитор.",
      ),
    ).toBeTruthy();
    expect(screen.getByRole("timer").textContent).toBe("30");
    expect(field().disabled).toBe(false);
    expect(document.activeElement).toBe(field());
  });

  it("перед игрой идёт отсчёт, фильм и поле появляются после него", async () => {
    await open("/game", game({ starts_in_ms: 5_000 }));
    expect(screen.getByRole("heading", { level: 1 }).textContent).toContain("вы ходите первым");
    expect(screen.getByRole("timer").textContent).toBe("5");
    expect(screen.queryByRole("combobox")).toBeNull();
    expect(screen.queryByText("Фильм 1")).toBeNull();
    await wait(5_200);
    expect(screen.getByText("Фильм 1", { selector: ".cap__title" })).toBeTruthy();
    expect(screen.getByRole("timer").textContent).toBe("30");
    expect(document.activeElement).toBe(field());
  });

  it("в чужой ход всё закрыто и видно, кто ходит", async () => {
    await open("/game", game({ current_turn_user_id: "rival" }));
    expect(field().disabled).toBe(true);
    expect(field().placeholder).toBe("Сейчас ходит Соперник");
    for (const name of ["Подсказка", "+15 секунд", "Пропуск", "Блок"]) expect(off(name)).toBe(true);
    expect(document.querySelector(".timer__note")?.textContent).toBe("Ходит Соперник");
  });

  it("исчерпанная связь названа", async () => {
    const spent = { ...move(5, "rival"), links: [{ ...move(5, "rival").links[0]!, uses: 4 }] };
    await open("/game", game({ chain: [...game().chain, spent] }));
    expect(screen.getByText("Уже 4 раза, больше нельзя: Общий Актёр.")).toBeTruthy();
    expect(document.querySelector(".tie__uses[data-out]")?.textContent).toBe("4 из 4");
  });

  it("после пропуска сказано, кто пропустил", async () => {
    const players = (mine: number, rival: number) =>
      game().players.map((p, i) => ({ ...p, skips_left: i ? rival : mine })) as Game["players"];
    await open("/game", game({ players: players(0, 1), current_turn_user_id: "rival" }));
    expect(screen.getByText(/^Вы пропустили ход\. Фильм прежний\./)).toBeTruthy();
    cleanup();
    const chain = [...game().chain, move(5, "me")];
    await open("/game", game({ players: players(1, 0), chain }));
    expect(screen.getByText(/^Соперник пропустил ход\. Фильм прежний\./)).toBeTruthy();
  });

  it("вошедший видит свой ник вместо поля, правила открываются с любой страницы", async () => {
    await open("/");
    expect(screen.queryByLabelText("Ник")).toBeNull();
    expect(screen.getAllByText("Я")).toHaveLength(2);
    fireEvent.click(screen.getByRole("button", { name: "Правила" }));
    expect(screen.getByRole("dialog").textContent).toContain("На ход 30 секунд");
    fireEvent.click(screen.getByRole("button", { name: "Понятно" }));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("вытесненная вкладка объясняет, что случилось", async () => {
    await open("/game", game());
    await act(async () => FakeSocket.last.fail(4001));
    expect(screen.getByRole("heading", { name: "Игра открыта в другой вкладке" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Играть здесь" }));
    expect(FakeSocket.all).toHaveLength(2);
  });

  it("итог показывает причину и цепочку, «Играть ещё» начинает поиск", async () => {
    await open("/game", game());
    const last = game({ chain: [...game().chain, move(5, "me")] });
    await act(async () =>
      FakeSocket.last.receive({
        type: "game_ended",
        payload: { winner_id: "rival", reason: "timeout", game: last, ratings: null },
      }),
    );
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe("Вы проиграли");
    expect(screen.getByText(/Ваше время вышло\..*2 фильма/)).toBeTruthy();
    expect(screen.getByText("Общий Актёр")).toBeTruthy();
    expect(screen.getByRole("link", { name: "Создать аккаунт" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Играть ещё" }));
    await wait(0);
    expect(screen.getByRole("button", { name: "Отменить" })).toBeTruthy();
    expect(FakeSocket.last.sent.map((m) => m.type)).toEqual(["find_match"]);
  });

  it("игра не началась: причина видна, «Играть» снова ищет", async () => {
    await open("/");
    const message = "Не удалось начать игру, попробуйте ещё раз через минуту";
    fireEvent.click(screen.getByRole("button", { name: "Найти соперника" }));
    await wait(0);
    await act(async () => {
      FakeSocket.last.receive({ type: "search_started", payload: {} });
      FakeSocket.last.receive({ type: "search_cancelled", payload: {} });
      FakeSocket.last.receive({ type: "error", payload: { code: "no_game", message } });
    });
    await wait(0);
    expect(screen.getByText(message)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Найти соперника" }));
    await wait(0);
    expect(FakeSocket.last.sent.map((m) => m.type)).toEqual(["find_match", "find_match"]);
    expect(screen.getByText(message)).toBeTruthy();
    await act(async () => FakeSocket.last.receive({ type: "search_started", payload: {} }));
    expect(screen.queryByText(message)).toBeNull();
    expect(screen.getByRole("button", { name: "Отменить" })).toBeTruthy();
  });

  it("гость вводит ник и сразу попадает в поиск", async () => {
    me = null;
    await open("/");
    const nickname = screen.getByLabelText<HTMLInputElement>("Ник");
    expect(nickname.value).toBe("");
    fireEvent.change(nickname, { target: { value: "Я" } });
    fireEvent.click(screen.getByRole("button", { name: "Найти соперника" }));
    await wait(0);
    expect(screen.getByText(/от 2 до 20/)).toBeTruthy();
    fireEvent.change(nickname, { target: { value: "Зритель" } });
    fireEvent.click(screen.getByRole("button", { name: "Найти соперника" }));
    await wait(0);
    expect(screen.getByRole("button", { name: "Отменить" })).toBeTruthy();
  });

  it("вошедший со страницы входа попадает на главную", async () => {
    me = user({ is_guest: false, email: "a@b.ru" });
    await open("/login");
    await wait(0);
    expect(screen.getByRole("button", { name: "Найти соперника" })).toBeTruthy();
  });

  it("неизвестный адрес: 404", async () => {
    await open("/nope");
    expect(screen.getByRole("heading", { name: "Такой страницы нет" })).toBeTruthy();
  });
});

describe("нельзя сворачивать игру", () => {
  const WARNING = "Вы свернули игру. Ещё раз, и это поражение.";
  const AHEAD = /Во время партии не сворачивайте игру/;
  afterEach(resetPage);

  it("предупреждение видно в строке слева и после обновления страницы", async () => {
    await open("/game", game());
    expect(screen.queryByText(WARNING)).toBeNull();
    await act(async () =>
      FakeSocket.last.receive({ type: "page_warning", payload: { warnings_left: 0 } }),
    );
    expect(screen.getByText(WARNING).closest("[role=status]")).not.toBeNull();
    cleanup();
    await open("/game", game({ page_warnings_left: 0 }));
    expect(screen.getByText(WARNING)).toBeTruthy();
  });

  it.each([
    ["rival", /Вы свернули игру\. Во время партии уходить со страницы нельзя\./],
    ["me", /Соперник свернул игру\./],
  ])("итог, победил %s", async (winner_id, text) => {
    await open("/game", null, { winner_id, reason: "left_page", game: game(), ratings: null });
    expect(screen.getByText(text)).toBeTruthy();
  });

  it("правила и поиск предупреждают заранее", async () => {
    await open("/");
    fireEvent.click(screen.getByRole("button", { name: "Правила" }));
    expect(
      screen.getByText(
        "Во время партии нельзя сворачивать игру и уходить на другую вкладку. Дольше 3 секунд или второй раз: поражение.",
      ),
    ).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Понятно" }));
    fireEvent.click(screen.getByRole("button", { name: "Найти соперника" }));
    await wait(0);
    expect(screen.getByText(AHEAD)).toBeTruthy();
  });

  it.each([
    ["me", "Ваш ход"],
    ["rival", "Игра началась"],
  ])("началась в фоне, ходит %s: заголовок вкладки «%s»", async (current_turn_user_id, title) => {
    await open("/");
    act(() => setVisible(false));
    await act(async () =>
      FakeSocket.last.receive({
        type: "game_started",
        payload: { game: game({ current_turn_user_id }) },
      }),
    );
    expect(document.title).toContain(title);
    act(() => setVisible(true));
    expect(document.title).toContain(current_turn_user_id === "me" ? "Ваш ход" : "Ходит Соперник");
  });
});

describe("помощь", () => {
  const rivalTurn = (extra: Partial<Game> = {}) =>
    game({
      current_turn_user_id: "rival",
      chain: [...game().chain, move(5, "me")],
      block_remaining_ms: 10_000,
      ...extra,
    });
  const update = (value: Game, event: "move" | "time" | "block") =>
    receive({ type: "turn_update", payload: { game: value, event } });
  const spend = (left: Partial<Game["players"][0]>, index = 0) =>
    game().players.map((p, i) => (i === index ? { ...p, ...left } : p)) as Game["players"];

  it("четыре плитки с остатком, нажатие видно до ответа сервера", async () => {
    await open("/game", game());
    const tiles = screen.getByRole("group", { name: "Помощь" }).querySelectorAll("button");
    expect([...tiles].map((e) => e.getAttribute("aria-label"))).toEqual([
      "Подсказка, осталось 2",
      "+15 секунд, осталось 1",
      "Пропуск, осталось 1",
      "Блок, осталось 1",
    ]);
    expect(tile("+15 секунд").title).toMatch(/15 секунд к вашему ходу/);
    fireEvent.click(tile("+15 секунд"));
    expect(tile("+15 секунд").getAttribute("aria-busy")).toBe("true");
    fireEvent.click(tile("+15 секунд"));
    expect(sent()).toEqual(["use_time"]);
    expect(field().disabled).toBe(false);
  });

  it("недоступная плитка объясняет, почему, и ничего не шлёт", async () => {
    await open("/game", game());
    fireEvent.click(tile("Блок"));
    expect(sent()).toEqual([]);
    expect(document.querySelector(".help__tip")?.textContent).toMatch(/в первые 10 секунд хода соперника/);
    cleanup();
    await open("/game", rivalTurn());
    fireEvent.focus(tile("Пропуск"));
    expect(document.querySelector(".help__tip")?.textContent).toMatch(/в ваш ход/);
  });

  it("открытую подсказку к этому же фильму второй раз не взять", async () => {
    await open("/game", game({ hint: { movie_id: 1, persons: [] } }));
    expect(off("Подсказка")).toBe(true);
  });

  it("+15: текст и список на месте, время растёт, соперник назван", async () => {
    await open("/game", game({ turn_remaining_ms: 12_000 }));
    type("фильм");
    await wait(250);
    await answer([movie(5), movie(6)]);
    fireEvent.click(tile("+15 секунд"));
    const players = spend({ time_left: 0 });
    await update(game({ turn_remaining_ms: 26_000, players }), "time");
    expect(field().value).toBe("фильм");
    expect(screen.getAllByRole("option")).toHaveLength(2);
    expect(document.querySelector(".timer__bonus")?.textContent).toBe("+15");
    expect(Number(screen.getByRole("timer").textContent)).toBeLessThan(16);
    await wait(1_000);
    expect(screen.getByRole("timer").textContent).toBe("25");
    await wait(2_000);
    expect(document.querySelector(".timer__bonus")).toBeNull();
    expect(off("+15 секунд")).toBe(true);
    expect(screen.getByText("Вы взяли +15 секунд.")).toBeTruthy();
    cleanup();
    await open("/game", rivalTurn());
    await update(rivalTurn({ turn_remaining_ms: 40_000, players: spend({ time_left: 0 }, 1) }), "time");
    expect(screen.getByText("Соперник взял +15 секунд.")).toBeTruthy();
  });

  it("блок доступен только первые секунды хода соперника", async () => {
    await open("/game", rivalTurn());
    expect(off("Блок")).toBe(false);
    expect(tile("Блок").textContent).toContain("10 с");
    await wait(4_000);
    expect(tile("Блок").textContent).toContain("6 с");
    expect(document.querySelector(".help__tip")?.textContent).toContain("Общий Актёр");
    fireEvent.click(tile("Блок"));
    expect(sent()).toEqual(["use_block"]);
    cleanup();
    await open("/game", rivalTurn());
    await wait(10_100);
    expect(off("Блок")).toBe(true);
  });

  it("блок виден обоим: имя перечёркнуто, текст и список соперника на месте", async () => {
    const mine = (extra: Partial<Game> = {}) => game({ chain: [...game().chain, move(5, "rival")], ...extra });
    const blocked = move(5, "me").links[0]!;
    await open("/game", mine());
    type("фильм");
    await wait(250);
    await answer([movie(6)]);
    await update(mine({ blocked, players: spend({ blocks_left: 0 }, 1) }), "block");
    expect(field().value).toBe("фильм");
    expect(screen.getAllByRole("option")).toHaveLength(1);
    expect(document.querySelector(".tie[data-blocked] s")?.textContent).toBe("Общий Актёр");
    expect(
      screen.getByText("Соперник закрыл: Общий Актёр. Фильм, где есть Общий Актёр, сейчас не подойдёт."),
    ).toBeTruthy();
    await receive({
      type: "move_rejected",
      payload: { reason: "blocked", movie: movie(6), message: "Общий Актёр закрыт" },
    });
    expect(field().placeholder).toBe("Закрыто блоком: «Фильм 6»");
    cleanup();
    await open("/game", rivalTurn({ blocked, block_remaining_ms: 0, players: spend({ blocks_left: 0 }) }));
    expect(screen.getByText(/^Вы закрыли: Общий Актёр\./)).toBeTruthy();
  });

  it("закрыт не главный: зачёркнут он, а не тот, кто стоит в скобке", async () => {
    const main = { ...move(5, "me").links[0]!, uses: 4 };
    const next = { ...main, id: 8, name: "Второй Актёр", uses: 1 };
    const chain = [...game().chain, { ...move(5, "me"), links: [main, next] }];
    await open("/game", rivalTurn({ chain }));
    expect(document.querySelector(".help__tip")?.textContent).toContain("Второй Актёр");
    await update(rivalTurn({ chain, blocked: next, block_remaining_ms: 0 }), "block");
    expect([...document.querySelectorAll(".tie s")].map((e) => e.textContent)).toEqual(["Второй Актёр"]);
    expect(document.querySelector(".tie[data-blocked]")).toBeNull();
  });

  it("соперник успел назвать фильм: плитка блока снова обычная", async () => {
    await open("/game", rivalTurn());
    fireEvent.click(tile("Блок"));
    await receive({ type: "error", payload: { code: "bad_message", message: "" } });
    expect(tile("Блок").getAttribute("aria-busy")).toBeNull();
    expect(off("Блок")).toBe(false);
    expect(screen.queryByRole("alert", { name: /./ })).toBeNull();
    expect(document.querySelector(".help__tip")?.textContent).toMatch(/Блок остался у вас/);
  });

  it("после обрыва остаток больше 30 секунд виден целиком", async () => {
    await open("/game", game({ turn_remaining_ms: 44_000 }));
    expect(screen.getByRole("timer").textContent).toBe("44");
    expect(document.querySelector<HTMLElement>(".timer")!.style.getPropertyValue("--turn-left")).toBe("1");
  });

  it("уже названный фильм в поиске перечёркнут", async () => {
    await open("/game", game());
    type("фильм");
    await wait(250);
    await answer([movie(1), movie(5)]);
    const [used, free] = screen.getAllByRole("option");
    expect(used!.querySelector("s")?.textContent).toBe("Фильм 1");
    expect(used!.querySelector(".thumb__x")).toBeTruthy();
    expect(used!.textContent).toContain("Уже был в игре");
    expect(free!.querySelector("s, .thumb__x")).toBeNull();
    fireEvent.click(used!);
    expect(sent()).toEqual([]);
  });
});

describe("рейтинг", () => {
  it("виден в шапке и у обоих игроков", async () => {
    await open("/", null);
    expect(screen.getByRole("link", { name: "Я, рейтинг 1000" })).toBeTruthy();
    cleanup();
    await open("/game", game());
    const duel = screen.getByRole("group", { name: "Игроки" });
    expect([...duel.querySelectorAll("[title=Рейтинг]")].map((e) => e.textContent)).toEqual([
      ", рейтинг 1000",
      ", рейтинг 1040",
    ]);
  });

  it.each([
    ["me", 1016, "+16"],
    ["rival", 984, "−16"],
  ])("итог, победил %s: счёт доходит до %i", async (winner_id, after, delta) => {
    const ratings = [{ player_id: "me", before: 1000, after }];
    await open("/game", null, { winner_id, reason: "timeout", game: game(), ratings });
    const shown = document.querySelector(".change")!;
    expect(shown.querySelector(".change__now")?.textContent).toBe("1000");
    await wait(2_000);
    expect(shown.querySelector(".change__now")?.textContent).toBe(String(after));
    expect(shown.querySelector(".change__delta")?.textContent).toBe(delta);
    expect(screen.getByText(`Рейтинг был 1000, стал ${after}`)).toBeTruthy();
  });

  it("не менялся: ничего не показано", async () => {
    await open("/game", null, { winner_id: null, reason: "cancelled", game: game(), ratings: null });
    expect(document.querySelector(".change")).toBeNull();
  });
});
