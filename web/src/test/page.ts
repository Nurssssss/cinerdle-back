import { vi } from "vitest";

/** Вкладку свернули или вернули. */
export function setVisible(visible: boolean) {
  Object.defineProperty(document, "visibilityState", {
    value: visible ? "visible" : "hidden",
    configurable: true,
  });
  document.dispatchEvent(new Event("visibilitychange"));
}
export function setFocused(focused: boolean) {
  vi.spyOn(document, "hasFocus").mockReturnValue(focused);
  window.dispatchEvent(new Event(focused ? "focus" : "blur"));
}
/** mouse: точный указатель, как на компьютере. */
export function setDevice(kind: "mouse" | "touch") {
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: query.includes("fine") ? kind === "mouse" : kind === "touch",
  }));
}
export function resetPage() {
  Reflect.deleteProperty(document, "visibilityState");
}
