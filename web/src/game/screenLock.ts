/** Не даёт экрану погаснуть самому. Это удобство: без поддержки или с отказом игра работает так же. */
export class ScreenLock {
  private wanted = false;
  private requesting = false;
  private lock: WakeLockSentinel | null = null;

  constructor() {
    // Скрытой вкладке браузер блокировку не даёт, а взятую снимает сам.
    document.addEventListener("visibilitychange", () => void this.acquire());
  }

  set(wanted: boolean) {
    if (wanted === this.wanted) return;
    this.wanted = wanted;
    if (wanted) void this.acquire();
    else this.release();
  }

  private async acquire() {
    if (!this.wanted || this.lock || this.requesting) return;
    if (document.visibilityState === "hidden" || !navigator.wakeLock) return;
    this.requesting = true;
    try {
      const lock = await navigator.wakeLock.request("screen");
      if (!lock.released) {
        this.lock = lock;
        lock.addEventListener("release", () => {
          if (this.lock === lock) this.lock = null;
        });
      }
      if (!this.wanted) this.release();
    } catch {
      // Например, режим энергосбережения. Попробуем при следующем возврате на страницу.
    } finally {
      this.requesting = false;
    }
  }

  private release() {
    const { lock } = this;
    this.lock = null;
    lock?.release().catch(() => {});
  }
}
