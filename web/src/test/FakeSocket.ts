import { vi } from "vitest";
import type { ServerMessage } from "../api/types";

export class FakeSocket {
  static readonly OPEN = 1;
  static all: FakeSocket[] = [];
  static get last() {
    return FakeSocket.all.at(-1)!;
  }
  static install() {
    FakeSocket.all = [];
    vi.stubGlobal("WebSocket", FakeSocket);
    // Node подменяет localStorage своим, который без файла не работает.
    const items = new Map<string, string>();
    vi.stubGlobal("localStorage", {
      getItem: (key: string) => items.get(key) ?? null,
      setItem: (key: string, value: string) => void items.set(key, value),
      removeItem: (key: string) => void items.delete(key),
    });
  }

  readyState = 1;
  /** Что клиент сообщил о странице. Отдельно, чтобы не мешать остальным сообщениям. */
  pages: boolean[] = [];
  sent: { type: string; payload: unknown }[] = [];
  onmessage: ((event: { data: string }) => void) | null = null;
  onclose: ((event: { code: number }) => void) | null = null;

  constructor(readonly url: string) {
    FakeSocket.all.push(this);
  }
  send(data: string) {
    const message = JSON.parse(data);
    if (message.type === "page_state") this.pages.push(message.payload.visible);
    else this.sent.push(message);
  }
  close() {
    this.readyState = 3;
  }
  receive(message: ServerMessage) {
    this.onmessage?.({ data: JSON.stringify(message) });
  }
  fail(code = 1006) {
    this.readyState = 3;
    this.onclose?.({ code });
  }
}

export const respond = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status });
