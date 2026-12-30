import type { ReactNode } from "react";

/** Экран из слов и одного действия, на той же сетке, что и остальные. */
export function Notice({ title, children, action }: { title: string; children: ReactNode; action: ReactNode }) {
  return (
    <section className="two">
      <div className="say">
        <h1>{title}</h1>
        <p>{children}</p>
      </div>
      <div className="do">
        <div className="acts">{action}</div>
      </div>
    </section>
  );
}
