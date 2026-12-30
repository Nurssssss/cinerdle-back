import { useEffect, useRef } from "react";
import { Link } from "react-router";
import { Confetti } from "../components/Confetti";
import { RatingChange } from "../components/Rating";
import { Row, Slot } from "../components/Row";
import { usePageTitle } from "../components/usePageTitle";
import { useAppState, useClient } from "../game/context";
import { playersOf, type Ended } from "../game/state";
import { plural } from "../text";

const TITLES: Record<Ended["outcome"], string> = {
  win: "Вы выиграли",
  loss: "Вы проиграли",
  none: "Игра отменена",
  unknown: "Игра закончилась",
};

function reasonText({ outcome, reason }: Ended) {
  if (reason === "unknown") {
    return "Она завершилась, пока не было связи, и сервер не сообщил итог. Счёт есть в профиле.";
  }
  if (reason === "cancelled" || outcome === "none") {
    return "Она прервалась из-за сбоя на сервере. В статистику она не идёт.";
  }
  if (reason === "left_page") {
    return outcome === "win"
      ? "Соперник свернул игру."
      : "Вы свернули игру. Во время партии уходить со страницы нельзя.";
  }
  if (reason === "timeout") {
    return outcome === "win" ? "У соперника вышло время." : "Ваше время вышло.";
  }
  return outcome === "win" ? "Соперник сдался." : "Вы сдались.";
}

export function Result({ phase }: { phase: Ended }) {
  const client = useClient();
  const { user } = useAppState();
  const { game, outcome, reason } = phase;
  const { chain } = game;
  const { me, rival } = playersOf(game, user?.id);
  const lost = outcome === "loss";
  // Цепочка оборвалась на чьём-то месте: показываем его. У отменённой игры такого нет.
  const broken = lost || outcome === "win";
  usePageTitle(TITLES[outcome]);
  // Поле поиска исчезло вместе с партией: фокус на итог, чтобы его прочитал и скринридер.
  const title = useRef<HTMLHeadingElement>(null);
  useEffect(() => title.current?.focus({ preventScroll: true }), []);

  return (
    <div className="result" data-outcome={outcome}>
      {outcome === "win" && <Confetti />}
      <section className="verdict">
        <h1 ref={title} tabIndex={-1}>
          {TITLES[outcome]}
        </h1>
        <p>
          {reasonText(phase)} В{"\u00a0"}цепочке{" "}
          {plural(chain.length, "фильм", "фильма", "фильмов")}.
        </p>
        {phase.rating && <RatingChange before={phase.rating.before} after={phase.rating.after} />}
      </section>
      <Row
        chain={chain}
        label="Вся цепочка"
        linkLimit={game.link_limit}
        scroll
        slot={
          broken && (
            <Slot index={chain.length} caption={lost ? me.nickname : rival.nickname} lost={lost}>
              <span className="pic__name pic__wait">
                {reason === "timeout" && <span className="result__zero">0</span>}
                Обрыв
              </span>
            </Slot>
          )
        }
      />
      <div className="acts result__acts">
        <button type="button" className="button button--go" onClick={() => client.startSearch()}>
          Играть ещё
        </button>
        {user?.is_guest && (
          <Link className="button" to="/register">
            {outcome === "win" || user.wins > 0 ? "Сохранить победы" : "Создать аккаунт"}
          </Link>
        )}
      </div>
    </div>
  );
}
