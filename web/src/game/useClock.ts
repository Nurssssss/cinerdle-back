import { useEffect, useState } from "react";

const TICK_MS = 100;

/** performance.now, обновляемый с заданным шагом. Не зависит от перевода часов. */
function useNow(key: number) {
  const [now, setNow] = useState(() => performance.now());
  useEffect(() => {
    const update = () => setNow(performance.now());
    update();
    const timer = setInterval(update, TICK_MS);
    return () => clearInterval(timer);
  }, [key]);
  return now;
}

/** Сколько миллисекунд осталось до deadline, не меньше нуля. */
export function useRemaining(deadline: number) {
  return Math.max(0, deadline - useNow(deadline));
}

/** Сколько миллисекунд прошло с since. */
export function useElapsed(since: number) {
  return Math.max(0, useNow(since) - since);
}
