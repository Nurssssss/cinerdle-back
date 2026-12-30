import type { CSSProperties } from "react";
import { currentMovie, playersOf, type Playing } from "../game/state";
import { useRemaining } from "../game/useClock";
import { STAY_HERE } from "../text";
import { PosterPreload } from "./Poster";
import { Row, Slot } from "./Row";
import { usePageTitle } from "./usePageTitle";

/** Время приготовиться: кто с кем играет, кто начинает и что делать. */
export function Countdown({ phase, userId }: { phase: Playing; userId: string | undefined }) {
  const { game, startsAt } = phase;
  const seconds = Math.ceil(useRemaining(startsAt) / 1000);
  const { me, rival } = playersOf(game, userId);
  const first = game.current_turn_user_id === me.id;
  const movie = currentMovie(game);
  usePageTitle("Игра начинается");
  return (
    <>
      <Row
        chain={[]}
        label="Игроки"
        places={3}
        slot={
          <>
            <Slot index={0} filled>
              <span className="pic__name">{me.nickname}</span>
            </Slot>
            <Slot index={1}>
              <div className="timer" style={{ "--turn-left": 0 } as CSSProperties}>
                <span className="timer__value timer__value--big" role="timer" aria-label="До начала">
                  {seconds}
                </span>
              </div>
            </Slot>
            <Slot index={2} filled>
              <span className="pic__name">{rival.nickname}</span>
            </Slot>
          </>
        }
      />
      <section className="two">
        <div className="say">
          <div role="status">
            <h1>{first ? "Приготовьтесь, вы ходите первым" : `Первым ходит ${rival.nickname}`}</h1>
            <p>
              Сейчас появится фильм. {first ? "Назовите" : "Соперник назовёт, а потом и вы,"} другой,
              где есть кто-{"\u2060"}то из него: актёр, режиссёр или композитор. На ход{" "}
              {Math.round(game.turn_duration_ms / 1000)} секунд.
            </p>
            <p>{STAY_HERE}</p>
          </div>
        </div>
      </section>
      {movie && <PosterPreload movie={movie} />}
    </>
  );
}
