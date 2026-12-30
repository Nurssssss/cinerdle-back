import type { CSSProperties } from "react";

const PIECES = Array.from({ length: 70 }, (_, i) => {
  // Псевдослучайный разброс: одинаков при каждой отрисовке, поэтому ничего не прыгает.
  const spread = (salt: number) => ((i + 1) * salt) % 1;
  return {
    "--x": `${spread(0.618) * 100}vw`,
    "--drift": `${(spread(0.377) - 0.5) * 30}vw`,
    "--turn": `${360 + spread(0.531) * 900}deg`,
    "--size": `${8 + spread(0.713) * 10}px`,
    "--delay": `${spread(0.457) * 0.9}s`,
    "--time": `${2.4 + spread(0.291) * 1.8}s`,
  } as CSSProperties;
});

/** Победа: один раз сверху сыплются маленькие «постеры». */
export function Confetti() {
  return (
    <div className="confetti" aria-hidden="true">
      {PIECES.map((style, i) => (
        <i key={i} style={style} />
      ))}
    </div>
  );
}
