/** Сколько окно может быть без фокуса: хватает закрыть уведомление, но не поискать фильм. */
const BLUR_LIMIT_MS = 3_000;

/**
 * Следит, на странице ли человек. Скрытая вкладка значит «ушёл» сразу: ждать нельзя, браузер
 * может её заморозить. На компьютере рядом бывает второе окно с поиском, вкладка при этом видна,
 * поэтому там считается и долгая потеря фокуса. На телефоне фокус не показателен: его забирают
 * клавиатура и системные панели.
 */
export class PageWatch {
  private closing = false;
  private focused = document.hasFocus();
  /** Окно без фокуса дольше предела. */
  private away = false;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private reported: boolean | null = null;

  constructor(
    private readonly onChange: (visible: boolean) => void,
    onRestored: () => void,
  ) {
    document.addEventListener("visibilitychange", () => this.update());
    window.addEventListener("pagehide", () => {
      this.closing = true;
      this.update();
    });
    window.addEventListener("pageshow", (event) => {
      this.closing = false;
      this.update();
      // Страница вернулась из кэша браузера: её соединение уже мертво.
      if (event.persisted) onRestored();
    });
    window.addEventListener("blur", () => {
      this.focused = false;
      this.update();
    });
    window.addEventListener("focus", () => {
      this.focused = true;
      this.update();
    });
    this.update();
  }

  get visible() {
    return document.visibilityState !== "hidden" && !this.closing && !this.away;
  }

  /** Игра только началась. Если окно без фокуса, человек её ещё не заметил: ждать предела незачем. */
  gameStarted() {
    if (this.unfocused()) this.away = true;
    this.reported = this.visible;
  }

  private unfocused() {
    return (
      !this.focused &&
      !document.hasFocus() &&
      typeof matchMedia === "function" &&
      matchMedia("(hover: hover) and (pointer: fine)").matches
    );
  }

  private update() {
    if (!this.unfocused()) {
      clearTimeout(this.timer);
      this.timer = undefined;
      this.away = false;
    } else if (!this.away) {
      this.timer ??= setTimeout(() => {
        this.timer = undefined;
        this.away = this.unfocused();
        this.report();
      }, BLUR_LIMIT_MS);
    }
    this.report();
  }

  private report() {
    const { visible } = this;
    if (visible === this.reported) return;
    const first = this.reported === null;
    this.reported = visible;
    if (!first) this.onChange(visible);
  }
}
