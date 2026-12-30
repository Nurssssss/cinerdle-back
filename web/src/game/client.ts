import { api, isUnauthorized } from "../api/http";
import { GameSocket } from "../api/socket";
import type { ClientMessage, Movie, ServerMessage, User } from "../api/types";
import { PageWatch } from "./pageWatch";
import { ScreenLock } from "./screenLock";
import { initialState, isLight, reducer, type Action, type Pending, type State } from "./state";

/** Сколько ждём сервер после конца хода, прежде чем решить, что соединение мертво. */
const SILENCE_AFTER_DEADLINE_MS = 8_000;
/** Сколько ждём ответ на действие. Проверка хода может быть долгой. */
const REPLY_TIMEOUT_MS = 15_000;

/** Как часто во время поиска проверяем, что сервер нас слышит, и сколько ждём ответ. */
const SEARCH_CHECK_MS = 10_000;
const SEARCH_REPLY_MS = 8_000;

/** Как часто проверяем связь, пока ждём друга. */
const INVITE_CHECK_MS = 20_000;

/** Проверка хода на сервере длится до 12 с и может закончиться после конца хода. */
const SILENCE_WHILE_CHECKING_MS = 15_000;
/** Счёт после игры обычно готов сразу. Если нет, перечитываем с такими паузами. */
const STATS_RETRY_MS = [2_000, 5_000, 15_000, 30_000];

const SHOWN_KEY = "last_shown_result";
/** Хранилище может быть запрещено в браузере: тогда итог изредка покажется дважды. */
function loadShown(): string[] {
  try {
    const id = localStorage.getItem(SHOWN_KEY);
    return id ? [id] : [];
  } catch {
    return [];
  }
}
function saveShown(id: string) {
  try {
    localStorage.setItem(SHOWN_KEY, id);
  } catch {
    // Нечем помочь, игра работает и так.
  }
}

const socketUrl = () =>
  `${location.protocol === "https:" ? "wss" : "ws"}://${location.host}/api/v1/ws`;

/** До какого момента молчание сервера во время игры ещё нормально. */
function silenceLimit({ phase, connection, pending }: State): number | null {
  if (phase.name !== "playing" || connection !== "online") return null;
  const checking = phase.game.move_checking || pending?.type === "move";
  return phase.deadline + (checking ? SILENCE_WHILE_CHECKING_MS : SILENCE_AFTER_DEADLINE_MS);
}

/** Погасший экран в партии считается уходом, а в ожидании обрывает связь. */
const needsScreen = ({ phase, invite, connection }: State) =>
  connection !== "replaced" &&
  (phase.name === "playing" ||
    phase.name === "searching" ||
    (invite !== null && invite.status !== "expired"));

/** Состояние приложения вне React: один экземпляр, одно соединение. */
export class GameClient {
  private state: State = { ...initialState, shownResults: loadShown() };
  private readonly listeners = new Set<() => void>();
  private readonly socket: GameSocket;
  private readonly page: PageWatch;
  private readonly screen = new ScreenLock();
  private turnWatch: ReturnType<typeof setTimeout> | undefined;
  private replyWatch: ReturnType<typeof setTimeout> | undefined;
  private searchWatch: ReturnType<typeof setTimeout> | undefined;
  private inviteWatch: ReturnType<typeof setTimeout> | undefined;
  private joinWatch: ReturnType<typeof setTimeout> | undefined;
  private statsRetry: ReturnType<typeof setTimeout> | undefined;

  constructor(url = socketUrl()) {
    this.socket = new GameSocket(url, {
      onMessage: (message) => this.onMessage(message),
      onLost: () => this.dispatch({ type: "connection", status: "lost" }),
      onHandshakeFailed: () => void this.checkSession(),
      onReplaced: () => this.dispatch({ type: "connection", status: "replaced" }),
    });
    this.page = new PageWatch(
      () => this.sendPageState(),
      () => {
        const { connection } = this.state;
        if (connection !== "off" && connection !== "replaced") this.connect();
      },
    );
  }

  getState = () => this.state;
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  };

  async init() {
    this.dispatch({ type: "auth_loading" });
    try {
      this.signIn(await api.me());
    } catch (error) {
      this.dispatch(isUnauthorized(error) ? { type: "signed_out" } : { type: "auth_failed" });
    }
  }

  /** Cookie сменилась: соединение нужно открыть заново. */
  signIn(user: User) {
    this.dispatch({ type: "signed_in", user });
    this.connect();
  }

  async signOut() {
    await api.logout();
    this.socket.stop();
    this.dispatch({ type: "signed_out" });
  }

  sessionLost() {
    this.socket.stop();
    this.dispatch({ type: "signed_out", notice: "Сессия закончилась. Войдите снова." });
  }

  updateUser(user: User) {
    this.dispatch({ type: "user_updated", user });
  }

  async refreshUser() {
    try {
      this.updateUser(await api.me());
    } catch (error) {
      if (isUnauthorized(error)) this.sessionLost();
      // Иначе остаётся прежний счёт: hello обновит его при подключении.
    }
  }

  /** Счёт мог не успеть обновиться к итогу игры. Для человека это не ошибка, просто ждём. */
  private async refreshStats(attempt = 0) {
    clearTimeout(this.statsRetry);
    await this.refreshUser();
    if (this.state.awaitedGames === null) return;
    const pause = STATS_RETRY_MS[attempt];
    if (pause === undefined) this.dispatch({ type: "stats_gave_up" });
    else {
      clearTimeout(this.statsRetry);
      this.statsRetry = setTimeout(() => {
        // Счёт уже пришёл другим путём, или человек вышел.
        if (this.state.awaitedGames !== null) void this.refreshStats(attempt + 1);
      }, pause);
    }
  }

  /** Забрать игру из другой вкладки. */
  connect() {
    this.dispatch({ type: "connection", status: "connecting" });
    this.socket.restart();
  }

  startSearch() {
    const { phase, connection } = this.state;
    if (phase.name === "searching" || phase.name === "playing") return;
    this.dispatch({ type: "search_requested", now: performance.now() });
    if (connection === "replaced") this.connect();
    else this.socket.send({ type: "find_match" }); // Нет связи: заявка уйдёт после hello.
    this.watchSearch();
  }

  cancelSearch() {
    const sent = this.socket.send({ type: "cancel_search" });
    this.dispatch({ type: "cancel_requested", sent });
    this.watchSearch();
  }

  /** Ссылка для друга. Готовую сервер вернёт ту же самую. */
  createInvite() {
    const { phase, connection } = this.state;
    if (phase.name === "playing") return;
    this.dispatch({ type: "invite_requested" });
    if (connection === "replaced") this.connect();
    else this.socket.send({ type: "create_invite" }); // Нет связи: запрос уйдёт после hello.
    this.watchInvite();
  }

  cancelInvite() {
    // Без связи сервер хранит ссылку ещё две минуты, поэтому отмена уйдёт после hello.
    this.socket.send({ type: "cancel_invite" });
    this.dispatch({ type: "invite_cancel_requested" });
    this.watchInvite();
  }

  joinInvite(code: string) {
    const { phase, connection } = this.state;
    if (phase.name === "playing") return;
    this.dispatch({ type: "join_requested", code });
    if (connection === "replaced") {
      this.connect();
      this.dispatch({ type: "join_requested", code });
    } else this.sendJoin();
  }

  /** Человек ушёл со страницы приглашения. */
  forgetJoin() {
    this.dispatch({ type: "join_forgotten" });
  }

  move(movie: Movie) {
    this.act({ type: "make_move", payload: { movie_id: movie.id } }, { type: "move", movie });
  }
  skip() {
    this.act({ type: "skip_turn" }, { type: "skip" });
  }
  hint() {
    this.act({ type: "request_hint" }, { type: "hint" });
  }
  addTime() {
    this.act({ type: "use_time" }, { type: "time" });
  }
  block() {
    this.act({ type: "use_block" }, { type: "block" });
  }
  surrender() {
    this.act({ type: "leave_game" }, { type: "surrender" });
  }

  closeNotice() {
    this.dispatch({ type: "notice_closed" });
  }

  /** Уходить со страницы во время партии нельзя, решает сервер. */
  private sendPageState() {
    this.socket.send({ type: "page_state", payload: { visible: this.page.visible } });
  }

  private act(message: ClientMessage, pending: Pending) {
    const { phase, pending: current } = this.state;
    if (pending.type === "surrender") {
      // Сдаться можно всегда, даже пока проверяется ход.
      if (current?.type === "surrender") return;
    } else {
      if (phase.name === "playing" && phase.game.move_checking) return;
      // Ожидание помощи не должно мешать ходить, остальные действия идут по одному.
      if (current && (!isLight(current) || isLight(pending))) return;
    }
    if (this.socket.send(message)) this.dispatch({ type: "sent", pending });
    else this.dispatch({ type: "notice", text: "Нет связи с сервером. Действие не отправлено." });
  }

  private onMessage(message: ServerMessage) {
    this.dispatch({ type: "server", message, now: performance.now() });
    const { phase } = this.state;

    if (message.type === "game_started") this.page.gameStarted();
    if (message.type === "hello" || message.type === "game_started") this.sendPageState();
    if (message.type === "hello" && phase.name === "searching") {
      if (phase.cancelling) this.socket.send({ type: "cancel_search" });
      else if (!phase.confirmed) this.socket.send({ type: "find_match" });
    }
    if (message.type === "hello") {
      const status = this.state.invite?.status;
      if (status === "creating") this.socket.send({ type: "create_invite" });
      if (status === "cancelling") this.socket.send({ type: "cancel_invite" });
      this.sendJoin();
    }
    if (message.type === "game_ended") void this.refreshStats();
    if (message.type === "error") {
      const { code } = message.payload;
      // Наше представление об игре разошлось с сервером: hello покажет правду.
      const playing = phase.name === "playing";
      if ((code === "already_in_game" && !playing) || (code === "no_game" && playing)) {
        this.connect();
      }
    }
    this.watchSearch();
    this.watchInvite();
  }

  /** Нет ответа: соединение меняем, и hello отправит вход ещё раз. */
  private sendJoin() {
    const { join } = this.state;
    if (!join || join.error !== null) return;
    clearTimeout(this.joinWatch);
    if (!this.socket.send({ type: "join_invite", payload: { code: join.code } })) return;
    this.joinWatch = setTimeout(() => {
      if (this.state.join?.error === null && this.state.connection === "online") this.connect();
    }, REPLY_TIMEOUT_MS);
  }

  /** Как watchSearch: create_invite безопасно повторять, ответом будет та же ссылка. */
  private watchInvite() {
    clearTimeout(this.inviteWatch);
    const waiting = () =>
      this.state.connection === "online" &&
      this.state.invite !== null &&
      this.state.invite.status !== "expired";
    if (!waiting()) return;
    const reconnect = () => {
      if (waiting()) this.connect();
    };
    if (this.state.invite?.status !== "open") {
      this.inviteWatch = setTimeout(reconnect, SEARCH_REPLY_MS);
      return;
    }
    this.inviteWatch = setTimeout(() => {
      if (!waiting()) return;
      this.socket.send({ type: "create_invite" });
      this.inviteWatch = setTimeout(reconnect, SEARCH_REPLY_MS);
    }, INVITE_CHECK_MS);
  }

  /**
   * В очереди сервер может молчать сколько угодно, а обрыв браузер не заметит. Поэтому
   * повторяем find_match: место в очереди он не меняет, а сервер отвечает search_started.
   * Вызывается после каждой отправки и каждого сообщения и начинает отсчёт заново.
   */
  private watchSearch() {
    clearTimeout(this.searchWatch);
    const { phase } = this.state;
    if (!this.isQueued() || phase.name !== "searching") return;
    const reconnect = () => {
      if (this.isQueued()) this.connect();
    };
    if (!phase.confirmed || phase.cancelling) {
      this.searchWatch = setTimeout(reconnect, SEARCH_REPLY_MS);
      return;
    }
    this.searchWatch = setTimeout(() => {
      if (!this.isQueued()) return;
      this.socket.send({ type: "find_match" });
      this.searchWatch = setTimeout(reconnect, SEARCH_REPLY_MS);
    }, SEARCH_CHECK_MS);
  }

  /** Без связи следить не за чем: сокет переподключается сам, и hello начнёт отсчёт. */
  private isQueued() {
    return this.state.phase.name === "searching" && this.state.connection === "online";
  }

  private async checkSession() {
    try {
      await api.me();
    } catch (error) {
      if (isUnauthorized(error)) this.sessionLost();
    }
  }

  private dispatch(action: Action) {
    const previous = this.state;
    this.state = reducer(previous, action);
    if (this.state === previous) return;
    this.watch(previous);
    this.screen.set(needsScreen(this.state));
    const shown = this.state.shownResults.at(-1);
    if (shown && shown !== previous.shownResults.at(-1)) saveShown(shown);
    for (const listener of this.listeners) listener();
  }

  /** Браузер не замечает оборванное соединение, пока молчит. Замечаем по отсутствию ответа. */
  private watch(previous: State) {
    const { pending } = this.state;
    const limit = silenceLimit(this.state);
    if (limit !== silenceLimit(previous)) {
      clearTimeout(this.turnWatch);
      if (limit !== null) {
        this.turnWatch = setTimeout(() => this.connect(), limit - performance.now());
      }
    }
    if (pending !== previous.pending) {
      clearTimeout(this.replyWatch);
      if (pending) this.replyWatch = setTimeout(() => this.connect(), REPLY_TIMEOUT_MS);
    }
  }
}
