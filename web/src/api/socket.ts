import type { ClientMessage, ServerMessage } from "./types";

export const REPLACED_CODE = 4001;
const HELLO_TIMEOUT_MS = 10_000;
const MAX_DELAY_MS = 8_000;

/** 0,5, 1, 2, 4, 8 секунд и до 30 % разброса, чтобы клиенты не подключались разом. */
export const reconnectDelay = (attempt: number, random = Math.random()) =>
  Math.min(MAX_DELAY_MS, 500 * 2 ** attempt) * (1 + random * 0.3);

export type SocketHandlers = {
  onMessage(message: ServerMessage): void;
  /** Соединения нет, следующая попытка уже запланирована. */
  onLost(): void;
  /** Закрыто до первого сообщения: возможно, сессия больше не действует. */
  onHandshakeFailed(): void;
  onReplaced(): void;
};

/** Единственное соединение приложения. Живым считается только после первого сообщения. */
export class GameSocket {
  private ws: WebSocket | null = null;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private attempt = 0;
  private wanted = false;
  private greeted = false;

  constructor(
    private readonly url: string,
    private readonly handlers: SocketHandlers,
  ) {
    window.addEventListener("online", () => {
      if (this.wanted && !this.greeted) this.restart();
    });
    window.addEventListener("offline", () => {
      if (!this.wanted) return;
      this.drop();
      this.scheduleReconnect();
    });
  }

  /** Открыть заново с текущей cookie, без паузы. */
  restart() {
    this.drop();
    this.wanted = true;
    this.attempt = 0;
    this.open();
  }

  stop() {
    this.wanted = false;
    this.drop();
  }

  send(message: ClientMessage): boolean {
    if (!this.greeted || this.ws?.readyState !== WebSocket.OPEN) return false;
    this.ws.send(JSON.stringify({ payload: {}, ...message }));
    return true;
  }

  private open() {
    const ws = new WebSocket(this.url);
    this.ws = ws;
    // Соединение открылось, но сервер молчит: пробуем заново.
    this.timer = setTimeout(() => {
      this.drop();
      this.scheduleReconnect();
    }, HELLO_TIMEOUT_MS);

    ws.onmessage = (event) => {
      if (this.ws !== ws) return;
      let message: ServerMessage;
      try {
        message = JSON.parse(String(event.data)) as ServerMessage;
      } catch {
        return;
      }
      if (!this.greeted) {
        clearTimeout(this.timer);
        this.greeted = true;
        this.attempt = 0;
      }
      this.handlers.onMessage(message);
    };
    ws.onclose = (event) => {
      if (this.ws !== ws) return;
      const greeted = this.greeted;
      this.drop();
      if (event.code === REPLACED_CODE) {
        this.wanted = false;
        this.handlers.onReplaced();
        return;
      }
      this.scheduleReconnect();
      if (!greeted) this.handlers.onHandshakeFailed();
    };
  }

  private scheduleReconnect() {
    this.timer = setTimeout(() => this.open(), reconnectDelay(this.attempt++));
    this.handlers.onLost();
  }

  private drop() {
    clearTimeout(this.timer);
    const ws = this.ws;
    this.ws = null;
    this.greeted = false;
    ws?.close();
  }
}
