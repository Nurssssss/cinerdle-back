import { useEffect, useState, type CSSProperties, type ReactNode } from "react";
import { BLOCK_WINDOW_MS } from "../config";
import { useAppState, useClient } from "../game/context";
import { wholeName } from "../game/links";
import { currentMovie, playersOf, type Playing } from "../game/state";
import { useRemaining } from "../game/useClock";
import { ClockIcon, PeopleIcon, SkipIcon, WallIcon } from "./icons";

type Kind = "hint" | "time" | "skip" | "block";
type Item = {
  kind: Kind;
  name: string;
  icon: ReactNode;
  left: number;
  /** Что сделает нажатие. */
  about: string;
  /** Что видно, пока сервер отвечает. */
  sending: string;
  /** Почему нажать нельзя. null: можно. */
  refusal: string | null;
  use: () => void;
};

/** На телефоне наведения нет: объяснение после касания уходит само. */
const TIP_MS = 4_000;

const LATE = "Соперник уже назвал фильм. Блок остался у вас.";

/** Помощь: четыре плитки и строка, которая объясняет ту, на которую смотрят. */
export function Help({ phase, checking }: { phase: Playing; checking: boolean }) {
  const client = useClient();
  const { user, connection, pending } = useAppState();
  const { game } = phase;
  const { me, rival } = playersOf(game, user?.id);
  const mine = game.current_turn_user_id === me.id;
  const blockLeft = Math.min(BLOCK_WINDOW_MS, useRemaining(phase.blockUntil));
  const [shown, setShown] = useState<{ kind: Kind; touched: boolean } | null>(null);
  useEffect(() => {
    if (!shown?.touched) return;
    const timer = setTimeout(() => setShown(null), TIP_MS);
    return () => clearTimeout(timer);
  }, [shown]);

  const last = game.chain.at(-1);
  // Сервер закрывает самого заметного из тех, чья связь ещё не исчерпана.
  const main = last?.links.find(({ uses = 0 }) => uses < game.link_limit);
  const target = main && wholeName(main.name);

  const refuse = (left: number, now: string | null) => {
    if (left === 0) return "Уже потрачено.";
    if (connection !== "online") return "Нет связи с сервером.";
    return now;
  };
  const inMyTurn = mine ? (checking ? "Подождите: ход проверяется." : null) : "Можно взять только в ваш ход.";
  const hintOpen = game.hint !== null && game.hint.movie_id === currentMovie(game)?.id;
  const blockRefusal = () => {
    if (mine) return "Ставится в первые 10 секунд хода соперника.";
    if (blockLeft > 0) return null;
    if (game.blocked) return "Уже стоит.";
    if (!target) return "Сейчас некого закрыть.";
    return "Поздно: блок ставится в первые 10 секунд хода соперника.";
  };

  const items: Item[] = [
    {
      kind: "hint",
      name: "Подсказка",
      icon: <PeopleIcon />,
      left: me.hints_left,
      about: "Покажет людей из этого фильма. Время идёт дальше.",
      sending: "Открываем подсказку…",
      refusal: refuse(me.hints_left, inMyTurn ?? (hintOpen ? "Уже открыта для этого фильма." : null)),
      use: () => client.hint(),
    },
    {
      kind: "time",
      name: "+15 секунд",
      icon: <ClockIcon />,
      left: me.time_left,
      about: "Добавит 15 секунд к вашему ходу.",
      sending: "Добавляем время…",
      refusal: refuse(me.time_left, inMyTurn),
      use: () => client.addTime(),
    },
    {
      kind: "skip",
      name: "Пропуск",
      icon: <SkipIcon />,
      left: me.skips_left,
      about: "Передаст ход сопернику. Фильм останется прежним.",
      sending: "Передаём ход…",
      refusal: refuse(me.skips_left, inMyTurn),
      use: () => client.skip(),
    },
    {
      kind: "block",
      name: "Блок",
      icon: <WallIcon />,
      left: me.blocks_left,
      about: target
        ? `Не даст сопернику в этот ход связать фильм через: ${target}.`
        : "Не даст сопернику в этот ход связать фильм через главного человека.",
      sending: "Ставим блок…",
      refusal: refuse(me.blocks_left, blockRefusal()),
      use: () => client.block(),
    },
  ];

  const busy = items.find(({ kind }) => kind === pending?.type);
  const looked = items.find(({ kind }) => kind === shown?.kind);
  const block = items[3]!;
  const alive = block.refusal === null;
  let tip = "";
  const late = alive && phase.blockLate && (!looked || looked === block);
  if (busy) tip = busy.sending;
  else if (late) tip = LATE;
  else if (looked) tip = looked.refusal ?? looked.about;
  // Окно короткое, а на телефоне навести нечем: о нём говорим сами.
  else if (alive) tip = `Можно закрыть сопернику: ${target}.`;

  return (
    <div className="help">
      <div
        className="help__row"
        role="group"
        aria-label="Помощь"
        // Фокус остаётся в поле: не закрываются ни список, ни клавиатура телефона.
        onMouseDown={(event) => event.preventDefault()}
      >
        {items.map((item) => (
          <Tile
            key={`${item.kind} ${rival.id}`}
            item={item}
            busy={item === busy}
            waiting={pending !== null && pending.type !== "move"}
            window={item === block && alive ? blockLeft : null}
            onLook={(touched) => setShown({ kind: item.kind, touched })}
            onLeave={() => setShown((now) => (now?.kind === item.kind ? null : now))}
          />
        ))}
      </div>
      {/* То же самое скринридер читает из описания кнопки. */}
      <p className="help__tip" aria-hidden="true">
        {tip}
      </p>
      <span className="visually-hidden" role="status">
        {late && !busy && LATE}
      </span>
    </div>
  );
}

type TileProps = {
  item: Item;
  busy: boolean;
  /** Ждём ответа на другое нажатие. */
  waiting: boolean;
  /** Сколько ещё открыто окно для блока. */
  window: number | null;
  onLook: (touched: boolean) => void;
  onLeave: () => void;
};

function Tile({ item, busy, waiting, window, onLook, onLeave }: TileProps) {
  const { kind, name, icon, left, about, refusal, use } = item;
  // Остаток уменьшился: помощь только что сработала.
  const [seen, setSeen] = useState(left);
  const [used, setUsed] = useState(0);
  if (left !== seen) {
    setSeen(left);
    if (left < seen) setUsed(used + 1);
  }
  const state = left === 0 ? "spent" : refusal ? "off" : "ready";
  return (
    <button
      type="button"
      className={`tile tile--${kind}`}
      data-state={state}
      data-live={window !== null || undefined}
      aria-label={`${name}, осталось ${left}`}
      title={refusal ? `${about} ${refusal}` : about}
      // Не disabled: до плитки можно дойти клавиатурой и узнать, почему она закрыта.
      aria-disabled={refusal !== null || undefined}
      aria-busy={busy || undefined}
      onPointerEnter={(event) => event.pointerType === "mouse" && onLook(false)}
      onPointerLeave={(event) => event.pointerType === "mouse" && onLeave()}
      onFocus={() => onLook(false)}
      onBlur={onLeave}
      onClick={() => {
        if (refusal) onLook(true);
        else if (!busy && !waiting) use();
      }}
    >
      <span className="tile__icon" key={used} data-used={used > 0 || undefined}>
        {icon}
      </span>
      <span className="tile__name">{name}</span>
      <span className="tile__left">{window === null ? `×${left}` : `${Math.ceil(window / 1000)} с`}</span>
      {window !== null && (
        <span
          className="tile__window"
          style={{ "--left": window / BLOCK_WINDOW_MS } as CSSProperties}
        />
      )}
    </button>
  );
}
