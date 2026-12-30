import { useEffect, useRef, useState } from "react";
import { Link, Navigate } from "react-router";
import { Field } from "../components/Field";
import { Notice } from "../components/Notice";
import { TwoSeats } from "../components/TwoSeats";
import { usePageTitle } from "../components/usePageTitle";
import { useAppState, useClient } from "../game/context";
import { STAY_HERE } from "../text";

/** Создатель ждёт друга. */
export function MyInvite() {
  usePageTitle("Игра с другом");
  const client = useClient();
  const { user, phase, invite, connection } = useAppState();

  if (phase.name === "playing") return null; // Layout уже открывает игру.
  if (invite?.status === "expired") {
    return (
      <Notice
        title="Ссылка больше не действует"
        action={
          <>
            <button
              type="button"
              className="button button--primary"
              onClick={() => client.createInvite()}
            >
              Новая ссылка
            </button>
            <Link className="button" to="/">
              На главную
            </Link>
          </>
        }
      >
        Она живёт до 30 минут, а если вы без связи, то 15 минут. Друг по ней уже не войдёт.
      </Notice>
    );
  }
  // После обновления страницы о приглашении ещё расскажет сервер.
  const connecting = connection === "connecting" || connection === "lost";
  if (!user || (!invite && !connecting)) return <Navigate to="/" replace />;

  const cancelling = invite?.status === "cancelling";
  return (
    <>
      <TwoSeats
        nickname={user.nickname}
        waiting={invite?.code ? "Ждём друга" : "Подключаемся"}
      />
      <section className="two">
        <div className="say">
          <div role="status">
            <h1>{!invite ? "Подключаемся" : invite.code ? "Ждём друга" : "Готовим ссылку"}</h1>
          </div>
          <p>
            Отправьте другу ссылку. Игра начнётся сама, когда он нажмёт «Играть». Ссылка действует
            до 30{"\u00a0"}минут, пока вы на сайте.
          </p>
          <p>{STAY_HERE}</p>
        </div>
        <div className="do">
          {invite?.code && <ShareLink url={`${location.origin}/i/${invite.code}`} />}
          {invite && (
            <div className="acts">
              {invite.code && <ShareButton url={`${location.origin}/i/${invite.code}`} />}
              <button
                type="button"
                className="button"
                disabled={cancelling}
                onClick={() => client.cancelInvite()}
              >
                {cancelling ? "Отменяем…" : "Отменить"}
              </button>
            </div>
          )}
        </div>
      </section>
    </>
  );
}

function ShareLink({ url }: { url: string }) {
  const box = useRef<HTMLDivElement>(null);
  const [state, setState] = useState<"idle" | "copied" | "failed">("idle");

  useEffect(() => {
    if (state !== "copied") return;
    const timer = setTimeout(() => setState("idle"), 2500);
    return () => clearTimeout(timer);
  }, [state]);

  async function copy() {
    try {
      await navigator.clipboard.writeText(url);
      setState("copied");
    } catch {
      // Буфер закрыт, например без https: выделяем ссылку и пробуем старый способ.
      box.current?.querySelector("input")?.select();
      setState(document.execCommand?.("copy") ? "copied" : "failed");
    }
  }

  return (
    <div ref={box}>
      <Field
        label="Ссылка для друга"
        shortAction
        readOnly
        value={url}
        onFocus={(event) => event.target.select()}
        error={state === "failed" ? "Не получилось. Ссылка выделена, скопируйте её вручную." : null}
        action={
          <button type="button" className="button button--primary" onClick={() => void copy()}>
            {state === "copied" ? "Скопировано" : "Скопировать"}
          </button>
        }
      />
      <p className="visually-hidden" role="status">
        {state === "copied" && "Ссылка скопирована."}
      </p>
    </div>
  );
}

/** Системное окно «Поделиться» уместно на телефоне, на компьютере хватает копирования. */
function ShareButton({ url }: { url: string }) {
  const touch = typeof matchMedia === "function" && matchMedia("(pointer: coarse)").matches;
  if (!touch || !navigator.share) return null;
  return (
    <button
      type="button"
      className="button"
      onClick={() => {
        // Закрытое без отправки окно тоже приходит ошибкой. Ссылка всё равно на экране.
        navigator.share({ title: "Киногик", text: "Сыграем в Киногик?", url }).catch(() => {});
      }}
    >
      Поделиться
    </button>
  );
}
