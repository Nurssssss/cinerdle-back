import { useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import type { Movie } from "../api/types";
import type { Rejection } from "../game/state";
import { useMovieSearch } from "../game/useMovieSearch";
import { CrossIcon } from "./icons";
import { PosterPreload, Thumb } from "./Poster";

type Props = {
  /** Можно ли ходить: свой ход, есть связь, предыдущий ход уже проверен. */
  enabled: boolean;
  checking: boolean;
  placeholder: string;
  usedIds: ReadonlySet<number>;
  rejection: Rejection | null;
  /** Отказ в двух словах: встаёт прямо в поле. */
  rejectionText: string | null;
  /** Когда меняется, фокус возвращается в поле. */
  focusKey: unknown;
  onPick: (movie: Movie) => void;
};

export function MovieSearch(props: Props) {
  const { enabled, checking, placeholder, usedIds, rejection, rejectionText, focusKey, onPick } =
    props;
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const [text, setText] = useState("");
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  // Пока список закрыт (фильм выбран или нажат Esc), искать нечего.
  const { state, retry } = useMovieSearch(open ? text : "");
  const { movies } = state;

  const free = movies.flatMap((movie, index) => (usedIds.has(movie.id) ? [] : [index]));
  const current = free.includes(active) ? active : (free[0] ?? -1);
  const showPanel = open && enabled && state.status !== "idle";
  const refused = rejectionText !== null && text === "";

  useEffect(() => {
    if (enabled) input.current?.focus({ preventScroll: true });
  }, [enabled, focusKey]);
  // Фильм не подошёл: поле сразу пустое и готово к новой попытке.
  const rejectionId = rejection?.id;
  useEffect(() => {
    if (rejectionId !== undefined) setText("");
  }, [rejectionId]);

  useEffect(() => {
    if (showPanel) document.getElementById(`${id}-${current}`)?.scrollIntoView?.({ block: "nearest" });
  }, [current, id, showPanel]);

  // Список не выходит за экран, в том числе когда открыта клавиатура телефона.
  useLayoutEffect(() => {
    if (!showPanel) return;
    const view = window.visualViewport;
    const fit = () => {
      const top = input.current!.getBoundingClientRect().bottom + 8 - (view?.offsetTop ?? 0);
      const room = (view?.height ?? window.innerHeight) - top - 12;
      panel.current!.style.maxHeight = `${Math.max(150, room)}px`;
    };
    fit();
    view?.addEventListener("resize", fit);
    return () => view?.removeEventListener("resize", fit);
  }, [showPanel]);

  function pick(movie: Movie | undefined) {
    if (!movie || !enabled || usedIds.has(movie.id)) return;
    setText(movie.title);
    setOpen(false);
    onPick(movie);
  }

  function step(direction: 1 | -1) {
    if (free.length === 0) return;
    const position = free.indexOf(current);
    setActive(free[(position + direction + free.length) % free.length] ?? 0);
  }

  function onKeyDown(event: KeyboardEvent) {
    if (event.nativeEvent.isComposing) return;
    switch (event.key) {
      case "ArrowDown":
      case "ArrowUp":
        event.preventDefault();
        if (open) step(event.key === "ArrowDown" ? 1 : -1);
        else setOpen(true);
        break;
      case "Enter":
        event.preventDefault();
        if (open) pick(movies[current]);
        else setOpen(true);
        break;
      case "Escape":
        event.preventDefault();
        if (open) setOpen(false);
        else setText("");
        break;
    }
  }

  return (
    <div
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false);
      }}
    >
      <input
        ref={input}
        className="input"
        type="text"
        role="combobox"
        aria-label="Название фильма"
        aria-autocomplete="list"
        aria-expanded={showPanel && movies.length > 0}
        aria-controls={`${id}-list`}
        aria-activedescendant={showPanel && current >= 0 ? `${id}-${current}` : undefined}
        aria-invalid={refused || undefined}
        autoComplete="off"
        autoCorrect="off"
        spellCheck={false}
        enterKeyHint="search"
        maxLength={100}
        placeholder={refused ? rejectionText : placeholder}
        disabled={!enabled && !checking}
        readOnly={checking}
        value={text}
        onChange={(event) => {
          setText(event.target.value);
          setActive(0);
          setOpen(true);
        }}
        onKeyDown={onKeyDown}
      />
      <div
        ref={panel}
        className="search__panel"
        hidden={!showPanel}
        // Фокус остаётся в поле, иначе список закроется раньше клика.
        onMouseDown={(event) => event.preventDefault()}
      >
        <ul id={`${id}-list`} role="listbox" aria-label="Найденные фильмы">
          {showPanel &&
            movies.map((movie, index) => {
              const used = usedIds.has(movie.id);
              const original = movie.original_title !== movie.title ? movie.original_title : null;
              return (
                <li
                  key={movie.id}
                  id={`${id}-${index}`}
                  className="search__option"
                  role="option"
                  aria-selected={index === current}
                  aria-disabled={used || undefined}
                  onMouseMove={() => !used && index !== active && setActive(index)}
                  onClick={() => pick(movie)}
                >
                  {used ? (
                    <span className="thumb-used">
                      <Thumb movie={movie} />
                      <span className="thumb__x">
                        <CrossIcon />
                      </span>
                    </span>
                  ) : (
                    <Thumb movie={movie} />
                  )}
                  <span>
                    {used ? <s>{movie.title}</s> : movie.title}
                    <small>
                      {used
                        ? "Уже был в игре"
                        : [original, movie.year].filter(Boolean).join(", ")}
                    </small>
                  </span>
                </li>
              );
            })}
        </ul>
        <div className="search__status" role="status">
          {state.status === "loading" && "Ищем…"}
          {state.status === "ready" && movies.length === 0 && "Ничего не нашлось"}
          {state.status === "error" && state.message}
        </div>
        {state.status === "error" && (
          <button
            type="button"
            className="button button--small"
            onClick={() => {
              retry();
              input.current?.focus();
            }}
          >
            Повторить поиск
          </button>
        )}
      </div>
      {/* Постер выделенного фильма едет заранее, чтобы после выбора встать сразу. */}
      {showPanel && movies[current] && <PosterPreload movie={movies[current]} />}
      <span className="visually-hidden" role="status">
        {showPanel && movies.length > 0 && `Найдено фильмов: ${movies.length}`}
      </span>
    </div>
  );
}
