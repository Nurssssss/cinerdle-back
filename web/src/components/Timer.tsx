import type { CSSProperties } from "react";
import { LOW_TIME_MS, TIME_BONUS_MS } from "../config";
import { useRemaining } from "../game/useClock";
import { easeOut, reducedMotion } from "../motion";

type Props = {
  deadline: number;
  duration: number;
  /** Когда в этом ходу добавили 15 секунд. */
  bonusAt?: number;
  mine: boolean;
  who: string;
};

/** За сколько прибавка доезжает до таймера и сколько видна надпись. */
const GROW_MS = 700;
const BONUS_SHOWN_MS = 1_800;

/** Заполненность пустого места и секунды в нём. */
export function Timer({ deadline, duration, bonusAt, mine, who }: Props) {
  const remaining = useRemaining(deadline);
  const since = bonusAt === undefined ? Infinity : performance.now() - bonusAt;
  // Время уже прибавлено, на экране оно дорастает за мгновение.
  const lag = since < GROW_MS && !reducedMotion() ? TIME_BONUS_MS * (1 - easeOut(since / GROW_MS)) : 0;
  const shown = Math.max(0, remaining - lag);
  const full = duration + (bonusAt === undefined ? 0 : TIME_BONUS_MS);
  const low = remaining <= LOW_TIME_MS;
  const style = { "--turn-left": Math.min(1, shown / full) } as CSSProperties;
  return (
    <div className="timer" style={style} data-low={low || undefined} data-mine={mine || undefined}>
      <span className="timer__value" role="timer" aria-label="Секунд до конца хода">
        {Math.ceil(shown / 1000)}
      </span>
      {since < BONUS_SHOWN_MS && (
        <span className="timer__bonus" key={bonusAt} aria-hidden="true">
          +15
        </span>
      )}
      {remaining === 0 ? (
        <span className="timer__note">ждём решение сервера</span>
      ) : (
        !mine && (
          <span className="timer__note" aria-hidden="true">
            {who}
          </span>
        )
      )}
      <span className="visually-hidden" role="status">
        {mine && low && remaining > 0 ? "Осталось меньше 10 секунд" : ""}
      </span>
    </div>
  );
}
