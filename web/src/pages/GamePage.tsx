import { useEffect, useState } from "react";
import { Navigate } from "react-router";
import type { Hint } from "../api/types";
import { Countdown } from "../components/Countdown";
import { Help } from "../components/Help";
import { MovieSearch } from "../components/MovieSearch";
import { Notice } from "../components/Notice";
import { Face, RefusedPoster } from "../components/Poster";
import { Row, Slot } from "../components/Row";
import { Timer } from "../components/Timer";
import { usePageTitle } from "../components/usePageTitle";
import { useAppState, useClient } from "../game/context";
import { linkSummary, usedUp, wholeName } from "../game/links";
import { useRemaining } from "../game/useClock";
import { currentMovie, isLight, playersOf, type Playing, type Rejection } from "../game/state";
import { ROLE_NAMES } from "../text";
import { Result } from "./Result";

export function GamePage() {
  const client = useClient();
  const { phase, connection } = useAppState();
  if (phase.name === "ended") return <Result phase={phase} />;
  if (connection === "replaced") {
    return (
      <Notice
        title="Игра открыта в другой вкладке"
        action={
          <button type="button" className="button button--primary" onClick={() => client.connect()}>
            Играть здесь
          </button>
        }
      >
        Играть можно только в одном месте. Продолжите там или перенесите игру сюда.
      </Notice>
    );
  }
  if (phase.name === "playing") return <Match phase={phase} />;
  if (phase.name === "searching") return <Navigate to="/search" replace />;
  // Обновили страницу: есть ли игра, станет известно из hello.
  if (connection === "connecting" || connection === "lost") {
    return (
      <div className="two">
        <p className="soft" role="status">
          Проверяем, идёт ли игра…
        </p>
      </div>
    );
  }
  return <Navigate to="/" replace />;
}

/** Видел ли человек эту игру: она могла начаться, пока вкладка в фоне. */
function useSeen() {
  const [seen, setSeen] = useState(() => document.visibilityState !== "hidden");
  useEffect(() => {
    const check = () => {
      if (document.visibilityState !== "hidden") setSeen(true);
    };
    document.addEventListener("visibilitychange", check);
    return () => document.removeEventListener("visibilitychange", check);
  }, []);
  return seen;
}

/** Сначала отсчёт, потом сама игра. */
function Match({ phase }: { phase: Playing }) {
  const { user } = useAppState();
  // Часы отстают от сообщения на долю секунды. Без проверки starts_in_ms отсчёт мелькал бы
  // посреди партии и стирал набранное.
  const remaining = useRemaining(phase.startsAt);
  const waiting = phase.game.starts_in_ms > 0 && remaining > 0;
  return waiting ? <Countdown phase={phase} userId={user?.id} /> : <Board phase={phase} />;
}

function Board({ phase }: { phase: Playing }) {
  const client = useClient();
  const { user, connection, pending } = useAppState();
  const { game, deadline, rejection } = phase;
  const { chain } = game;
  const { me, rival } = playersOf(game, user?.id);
  const movie = currentMovie(game);
  const mine = game.current_turn_user_id === me.id;
  const online = connection === "online";
  const checking = mine && online && (pending?.type === "move" || game.move_checking);
  const trying = checking && pending?.type === "move" ? pending.movie : null;
  const canMove = mine && online && !checking && (pending === null || isLight(pending));
  const hint = game.hint && game.hint.movie_id === movie?.id ? game.hint : null;
  const turnText = mine ? "Ваш ход" : `Ходит ${rival.nickname}`;
  const out = usedUp(chain, game.link_limit).map(({ name }) => wholeName(name));
  const blocked = game.blocked && wholeName(game.blocked.name);
  const seen = useSeen();
  usePageTitle(seen || mine ? turnText : "Игра началась");

  let placeholder = "Название фильма";
  if (!online) placeholder = "Ждём связь";
  else if (!mine) placeholder = `Сейчас ходит ${rival.nickname}`;

  let text = storyText(phase, me.id);
  if (!online) text = "Нет связи с сервером. Подключаемся снова, время хода идёт.";
  else if (pending?.type === "move") text = `Проверяем «${pending.movie.title}»…`;
  else if (checking) text = "Проверяем ваш ход…";
  else if (hint) text = `Снимались и работали в фильме «${movie?.title}»:`;
  else if (rejection) text = rejectionDetails(rejection, movie?.title, blocked);

  return (
    <>
      <Row
        chain={chain}
        trying={trying}
        label="Цепочка фильмов"
        dimPast
        linkLimit={game.link_limit}
        blocked={game.blocked}
        slot={
          !trying && (
            <Slot key="slot" index={chain.length} caption={turnText}>
              <Timer
                deadline={deadline}
                duration={game.turn_duration_ms}
                bonusAt={phase.bonus?.at}
                mine={mine}
                who={turnText}
              />
              {rejection?.movie && <RefusedPoster key={rejection.id} movie={rejection.movie} />}
            </Slot>
          )
        }
      />
      <section className="two">
        <div className="say">
          <div role="status">
            <h1>{turnText}</h1>
            {game.page_warnings_left === 0 && (
              <p>Вы свернули игру. Ещё раз, и это поражение.</p>
            )}
            {!rival.connected && online && (
              <p>{rival.nickname} без связи. Время идёт, вернуться в игру ещё можно.</p>
            )}
            {blocked && (
              <p className="say__block">
                {mine
                  ? `Соперник закрыл: ${blocked}. Фильм, где есть ${blocked}, сейчас не подойдёт.`
                  : `Вы закрыли: ${blocked}. Сопернику сейчас не подойдёт фильм, где есть ${blocked}.`}
              </p>
            )}
            {phase.bonus && <p>{mine ? "Вы взяли" : "Соперник взял"} +15 секунд.</p>}
            <p>{text}</p>
            {out.length > 0 && (
              <p>
                Уже 4 раза, больше нельзя: {out.slice(0, 5).join(", ")}
                {out.length > 5 && ` и ещё ${out.length - 5}`}.
              </p>
            )}
          </div>
          {hint && online && <Cast hint={hint} />}
        </div>
        <div className="do turn" data-locked={!mine || undefined}>
          <MovieSearch
            // Новый фильм в цепочке: старый текст больше не нужен.
            key={chain.length}
            enabled={canMove}
            checking={checking}
            placeholder={placeholder}
            usedIds={new Set(chain.map((item) => item.movie.id))}
            rejection={rejection}
            rejectionText={rejection && canMove ? rejectionTitle(rejection) : null}
            focusKey={hint?.movie_id}
            onPick={(picked) => client.move(picked)}
          />
          <p className="visually-hidden" role="alert">
            {rejection && <span key={rejection.id}>{rejectionTitle(rejection)}</span>}
          </p>
          <Help phase={phase} checking={checking} />
        </div>
      </section>
    </>
  );
}

function Cast({ hint }: { hint: Hint }) {
  if (hint.persons.length === 0) return <p>Подсказать некого: связи этих людей исчерпаны.</p>;
  return (
    <ul className="cast" aria-label="Подсказка">
      {hint.persons.map((person) => (
        <li className="cast__item" key={person.id}>
          <Face person={person} />
          <span>
            {person.name}
            {person.role !== "actor" && <small>{ROLE_NAMES[person.role] ?? person.role}</small>}
          </span>
        </li>
      ))}
    </ul>
  );
}

/** Что делать. Название текущего фильма в задании снимает вопрос «с чем связать». */
const task = (title: string | undefined) =>
  title
    ? `Назовите фильм, где есть кто-то из «${title}»: актёр, режиссёр или композитор.`
    : "Назовите фильм с тем же актёром, режиссёром или композитором.";

/** Что произошло перед этим ходом. Выводится из самой игры, поэтому переживает обрыв связи. */
export function storyText({ game }: Playing, myId: string) {
  const last = game.chain.at(-1);
  const mine = game.current_turn_user_id === myId;
  const goal = mine ? ` ${task(last?.movie.title)}` : " Следующий ход ваш.";
  const mover = game.players.find(({ id }) => id !== game.current_turn_user_id);
  // Ходит тот же, кто назвал последний фильм: значит, другой свой ход пропустил.
  // У стартового фильма автора нет, там пропуск виден по остатку.
  const skipped =
    last?.player_id === null
      ? mover?.skips_left === 0
      : last?.player_id === game.current_turn_user_id;
  if (skipped) {
    return (mine ? "Соперник пропустил ход." : "Вы пропустили ход.") + " Фильм прежний." + goal;
  }
  if (!last || last.player_id === null) {
    return (mine ? "Вы ходите первым." : "Соперник ходит первым.") + goal;
  }
  const who = mine ? "Соперник назвал" : "Вы назвали";
  const common = linkSummary(last.links);
  return `${who} «${last.movie.title}». ${common}${goal}`;
}

const nameOf = ({ movie }: Rejection) => (movie ? `«${movie.title}»` : "этот фильм");

function rejectionTitle(rejection: Rejection) {
  const titles: Record<Rejection["reason"], string> = {
    not_connected: "Не связан",
    already_used: "Уже был",
    links_used_up: "Связь исчерпана",
    blocked: "Закрыто блоком",
    movie_not_found: "Нет в базе",
    check_failed: "Не проверили",
  };
  return `${titles[rejection.reason] ?? "Не принят"}: ${nameOf(rejection)}`;
}

function rejectionDetails(
  { reason, message, movie }: Rejection,
  current: string | undefined,
  blocked: string | null,
) {
  const details: Record<Rejection["reason"], string> = {
    not_connected: `${movie && current ? `В «${movie.title}» нет никого из «${current}». ` : ""}${task(current)}`,
    already_used: "Один фильм нельзя назвать дважды. Назовите другой.",
    links_used_up: message,
    blocked: blocked && movie ? `В «${movie.title}» есть ${blocked}. Назовите другой фильм.` : message,
    movie_not_found: "Назовите другой фильм.",
    check_failed: "База фильмов не ответила. Выберите фильм ещё раз или назовите другой.",
  };
  return details[reason] ?? message;
}
