import { useEffect, useState } from "react";
import { easeOut, reducedMotion } from "../motion";
import { RankIcon } from "./icons";

/** Рейтинг рядом с ником. Число само по себе непонятно, поэтому оно подписано. */
export function Rating({ value }: { value: number }) {
  return (
    <span className="rating" title="Рейтинг">
      <RankIcon />
      <span className="visually-hidden">, рейтинг </span>
      {value}
    </span>
  );
}

const COUNT_DELAY_MS = 500;
const COUNT_MS = 900;

function useCount(from: number, to: number) {
  const [value, setValue] = useState(() => (reducedMotion() ? to : from));
  useEffect(() => {
    if (reducedMotion()) return setValue(to);
    const start = performance.now() + COUNT_DELAY_MS;
    let frame = 0;
    const step = () => {
      const part = Math.min(1, Math.max(0, (performance.now() - start) / COUNT_MS));
      setValue(Math.round(from + (to - from) * easeOut(part)));
      if (part < 1) frame = requestAnimationFrame(step);
    };
    step();
    return () => cancelAnimationFrame(frame);
  }, [from, to]);
  return value;
}

/** Что партия сделала с рейтингом: 1000 → 1016, +16. */
export function RatingChange({ before, after }: { before: number; after: number }) {
  const now = useCount(before, after);
  const delta = after - before;
  return (
    <div className="change" data-sign={Math.sign(delta)}>
      <span className="visually-hidden">{`Рейтинг был ${before}, стал ${after}`}</span>
      <span className="change__in" aria-hidden="true">
        <span className="change__label">Рейтинг</span>
        <span>{before}</span>
        <span className="change__arrow">→</span>
        <span className="change__now">{now}</span>
        <span className="change__delta">
          {delta > 0 ? "+" : delta < 0 ? "−" : ""}
          {Math.abs(delta)}
        </span>
      </span>
    </div>
  );
}
