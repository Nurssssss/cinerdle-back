import { Navigate } from "react-router";
import { TwoSeats } from "../components/TwoSeats";
import { usePageTitle } from "../components/usePageTitle";
import { useAppState, useClient } from "../game/context";
import type { Searching } from "../game/state";
import { useElapsed } from "../game/useClock";
import { STAY_HERE } from "../text";

export function Search() {
  usePageTitle("Поиск соперника");
  const { phase } = useAppState();
  if (phase.name === "playing") return null; // Layout уже открывает игру.
  if (phase.name !== "searching") return <Navigate to="/" replace />;
  return <Waiting phase={phase} />;
}

function Waiting({ phase }: { phase: Searching }) {
  const client = useClient();
  const { user, connection } = useAppState();
  const seconds = Math.floor(useElapsed(phase.since) / 1000);
  const inQueue = phase.confirmed && connection === "online";
  return (
    <>
      <TwoSeats
        nickname={user?.nickname}
        waiting={inQueue ? "Ищем соперника" : "Подключаемся"}
        seconds={seconds}
      />
      <section className="two">
        <div className="say">
          <div role="status">
            <h1>{inQueue ? "Ищем соперника" : "Подключаемся"}</h1>
          </div>
          <p>
            {inQueue
              ? "Игра начнётся сама, как только кто-то ещё захочет сыграть."
              : "Встанем в очередь, как только появится связь."}
          </p>
          <p>{STAY_HERE}</p>
        </div>
        <div className="do">
          <button
            type="button"
            className="button"
            disabled={phase.cancelling}
            onClick={() => client.cancelSearch()}
          >
            {phase.cancelling ? "Отменяем…" : "Отменить"}
          </button>
        </div>
      </section>
    </>
  );
}
