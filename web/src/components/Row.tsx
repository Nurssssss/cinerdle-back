import { useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";
import type { ChainItem, Link, Movie, Person } from "../api/types";
import { wholeName } from "../game/links";
import { ROLE_NAMES } from "../text";
import { LockIcon } from "./icons";
import { Face, Glow, Poster } from "./Poster";

const at = (index: number) => ({ "--i": index }) as CSSProperties;

const GLOW_FILMS = 5;

type RowProps = {
  chain: ChainItem[];
  /** Фильм, который сервер ещё проверяет: он уже стоит на своём месте, но без связи. */
  trying?: Movie | null;
  label: string;
  /** Пустые места в конце ряда: Slot. */
  slot?: ReactNode;
  /** Сколько мест занимает slot. */
  places?: number;
  /** Приглушить всё, кроме последней пары. */
  dimPast?: boolean;
  /** Предел связей на человека: под именем видно, сколько уже потрачено. */
  linkLimit?: number;
  /** Кто закрыт блоком: перечёркнут над последней парой. */
  blocked?: Person | null;
  /** Показать всю цепочку с прокруткой, начиная с конца. */
  scroll?: boolean;
};

/** Ряд постеров со скобками. Где стоит каждый, считает CSS по --n и --i. */
export function Row(props: RowProps) {
  const { chain, trying, label, slot, places = slot ? 1 : 0, dimPast, linkLimit, blocked, scroll } = props;
  const row = useRef<HTMLDivElement>(null);
  const [scrollable, setScrollable] = useState(false);
  // Фильмы, что были при открытии экрана, появляются без анимации.
  const [initial] = useState(chain.length);
  // Ключ у места один и тот же, поэтому принятый фильм не появляется второй раз.
  const films = trying ? [...chain.map(({ movie }) => movie), trying] : chain.map(({ movie }) => movie);
  const total = films.length + places;

  useLayoutEffect(() => {
    const element = row.current;
    if (!scroll || !element) return;
    const measure = () => {
      setScrollable(element.scrollWidth > element.clientWidth);
      element.scrollLeft = element.scrollWidth;
    };
    measure();
    window.addEventListener("resize", measure);
    return () => window.removeEventListener("resize", measure);
  }, [scroll, total]);

  const count = ({ name, uses }: Link) =>
    linkLimit && uses ? `${wholeName(name)} ${uses} из ${linkLimit}` : wholeName(name);

  return (
    <div
      ref={row}
      className={scroll ? "row row--scroll" : "row"}
      style={{ "--n": total } as CSSProperties}
      {...(scrollable && { tabIndex: 0, role: "group", "aria-label": `${label}, можно листать` })}
    >
      {chain.length > 0 && <Glow movies={chain.slice(-GLOW_FILMS).map(({ movie }) => movie)} />}
      <ol className="row__track" aria-label={label}>
        {films.map((movie, index) => {
          const [person, ...others] = chain[index]?.links ?? [];
          const isLast = index === chain.length - 1;
          const shut = isLast && !!person && person.id === blocked?.id;
          const classes = ["film"];
          if (dimPast && index < total - 2) classes.push("film--past");
          if (index >= initial) classes.push("film--new");
          if (index >= chain.length) classes.push("film--trying");
          return (
            <li className={classes.join(" ")} style={at(index)} key={index}>
              <Poster movie={movie} />
              <div className="cap">
                <span className="cap__title" title={movie.title}>
                  {movie.title}
                </span>
                <span className="cap__year">{movie.year}</span>
              </div>
              {person && (
                <div className="tie" data-blocked={shut || undefined}>
                  <span className="visually-hidden">Связь с предыдущим: </span>
                  <span className="tie__name">
                    {isLast && blocked && !shut && (
                      <span className="tie__shut">
                        <LockIcon />
                        <s>{wholeName(blocked.name)}</s>
                        <span className="visually-hidden"> не в этот ход. </span>
                      </span>
                    )}
                    <span className="tie__face">
                      <Face person={person} />
                      {shut && (
                        <span className="tie__lock">
                          <LockIcon />
                        </span>
                      )}
                    </span>
                    <span>
                      {shut ? <s>{wholeName(person.name)}</s> : wholeName(person.name)}
                      {others.length > 0 && (
                        <span className="tie__more" title={others.map(count).join(", ")}>
                          <span aria-hidden="true">+{others.length}</span>
                          <span className="visually-hidden">, а также {others.map(count).join(", ")}</span>
                        </span>
                      )}
                      <small>
                        {shut
                          ? "не в этот ход"
                          : person.role === "actor"
                            ? "в ролях"
                            : (ROLE_NAMES[person.role] ?? person.role)}
                        {!shut && linkLimit && person.uses && " "}
                        {!shut && linkLimit && person.uses && (
                          <span className="tie__uses" data-out={person.uses >= linkLimit || undefined}>
                            {person.uses} из {linkLimit}
                          </span>
                        )}
                      </small>
                    </span>
                  </span>
                </div>
              )}
            </li>
          );
        })}
        {slot}
      </ol>
    </div>
  );
}

type SlotProps = {
  index: number;
  children?: ReactNode;
  caption?: string;
  /** Место, на котором игрок проиграл. */
  lost?: boolean;
  /** Место занято игроком, а не ждёт фильма. */
  filled?: boolean;
};

/** Пустое место: сюда встанет следующий фильм, а пока в нём живёт время. */
export function Slot({ index, children, caption, lost, filled }: SlotProps) {
  return (
    <li
      className={filled ? "film" : "film film--slot"}
      style={at(index)} data-lost={lost || undefined}>
      <div className="pic">{children}</div>
      {caption && (
        <div className="cap">
          <span className="cap__title">{caption}</span>
        </div>
      )}
    </li>
  );
}
