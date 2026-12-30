import { useEffect, useState, type ReactNode } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { api, ApiError, errorText } from "../api/http";
import type { InviteInfo, WsErrorCode } from "../api/types";
import { Field } from "../components/Field";
import { Notice } from "../components/Notice";
import { usePageTitle } from "../components/usePageTitle";
import { useSubmit } from "../components/useSubmit";
import { useAppState, useClient } from "../game/context";
import { nicknameProblem, STAY_HERE } from "../text";

type Lookup = { info: InviteInfo } | { code: string; text: string } | null;

/** Друг открыл ссылку. Вход только по кнопке: предпросмотр в мессенджере не должен занимать место. */
export function FriendInvite() {
  const code = (useParams().code ?? "").toLowerCase();
  return <Invited code={code} key={code} />;
}

function Invited({ code }: { code: string }) {
  usePageTitle("Приглашение в игру");
  const client = useClient();
  const { phase, invite, join } = useAppState();
  const [attempt, setAttempt] = useState(0);
  const [lookup, setLookup] = useState<Lookup>(null);

  useEffect(() => {
    const abort = new AbortController();
    api.invite(code, abort.signal).then(
      (info) => setLookup({ info }),
      (error: unknown) => {
        if (abort.signal.aborted) return;
        setLookup({
          code: error instanceof ApiError ? error.code : "internal",
          text: errorText(error),
        });
      },
    );
    return () => abort.abort();
  }, [code, attempt]);

  useEffect(() => () => client.forgetJoin(), [client]);

  const check = () => {
    client.forgetJoin();
    setLookup(null);
    setAttempt((n) => n + 1);
  };
  const enter = () => client.joinInvite(code);

  if (phase.name === "playing") {
    return (
      <Notice
        title="Сначала закончите игру"
        action={
          <Link className="button button--primary" to="/game">
            Вернуться в игру
          </Link>
        }
      >
        Войти по приглашению можно после неё.
      </Notice>
    );
  }

  const refusal: WsErrorCode | null = join?.code === code ? join.error : null;
  if (invite?.code === code || refusal === "own_invite") {
    return (
      <Notice
        title="Это ваша ссылка"
        action={
          <Link className="button button--primary" to={invite ? "/invite" : "/"}>
            {invite ? "К приглашению" : "На главную"}
          </Link>
        }
      >
        Отправьте её другу: сыграть с самим собой нельзя.
      </Notice>
    );
  }
  if (!lookup) {
    return (
      <section className="two">
        <p className="soft" role="status">
          Открываем приглашение…
        </p>
      </section>
    );
  }

  const failed = "code" in lookup ? lookup : null;
  if (refusal === "invite_not_found" || failed?.code === "invite_not_found") return <Gone />;
  if (refusal === "rate_limited" || failed?.code === "rate_limited") {
    return (
      <Notice
        title="Слишком много попыток"
        action={<Retry onClick={failed ? check : enter}>Повторить</Retry>}
      >
        Подождите минуту и попробуйте снова.
      </Notice>
    );
  }
  if (failed) {
    return (
      <Notice
        title="Не удалось открыть приглашение"
        action={<Retry onClick={check}>Повторить</Retry>}
      >
        {failed.text}
      </Notice>
    );
  }

  const { info } = lookup as { info: InviteInfo };
  if (refusal === "invite_away" || (!info.online && !join)) {
    return (
      <Notice
        title={`${info.nickname} сейчас без связи`}
        action={<Retry onClick={check}>Проверить снова</Retry>}
      >
        Приглашение ещё в силе. Напишите другу, чтобы он вернулся на сайт, и проверьте снова.
      </Notice>
    );
  }
  if (refusal === "invite_busy") {
    return (
      <Notice
        title="По ссылке уже кто-то входит"
        action={<Retry onClick={enter}>Повторить</Retry>}
      >
        Место одно. Повторите через пару секунд: вдруг оно освободится.
      </Notice>
    );
  }
  if (refusal) {
    return (
      <Notice title="Игра не началась" action={<Retry onClick={enter}>Повторить</Retry>}>
        На сервере случился сбой. Приглашение ещё в силе, попробуйте снова.
      </Notice>
    );
  }
  return <Welcome code={code} host={info.nickname} />;
}

function Retry({ onClick, children }: { onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" className="button button--go" onClick={onClick}>
      {children}
    </button>
  );
}

function Gone() {
  const client = useClient();
  const { user } = useAppState();
  const navigate = useNavigate();
  return (
    <Notice
      title="Ссылка больше не действует"
      action={
        user ? (
          <button
            type="button"
            className="button button--go"
            onClick={() => {
              client.startSearch();
              navigate("/search");
            }}
          >
            Найти соперника
          </button>
        ) : (
          <Link className="button button--primary" to="/">
            На главную
          </Link>
        )
      }
    >
      Приглашение истекло, отменено, или по нему уже играют. Попросите друга прислать новую ссылку.
    </Notice>
  );
}

function Welcome({ code, host }: { code: string; host: string }) {
  const client = useClient();
  const { user, phase, invite, join } = useAppState();
  const [nickname, setNickname] = useState("");
  const [problem, setProblem] = useState<string | null>(null);
  const { busy, error, onSubmit } = useSubmit(async () => {
    if (!user) {
      const invalid = nicknameProblem(nickname);
      setProblem(invalid);
      if (invalid) return;
      client.signIn(await api.guest(nickname.trim()));
    }
    client.joinInvite(code);
  });
  const entering = busy || join !== null;
  const label = entering ? "Входим…" : "Играть";

  return (
    <section className="two">
      <div className="say">
        <h1>{host} зовёт сыграть</h1>
        <p>
          По очереди называйте фильм, где есть кто-то из предыдущего: актёр, режиссёр или
          композитор. На{"\u00a0"}ход 30{"\u00a0"}секунд.
        </p>
        <p>{STAY_HERE}</p>
        {phase.name === "searching" && <p>Поиск соперника остановится, когда начнётся эта игра.</p>}
        {invite?.code && <p>Ваша ссылка для друга перестанет действовать, когда начнётся эта игра.</p>}
      </div>
      <form className="do" onSubmit={onSubmit} noValidate>
        {user ? (
          <button className="button button--go" disabled={entering}>
            {label}
          </button>
        ) : (
          <Field
            label="Ник"
            name="nickname"
            autoComplete="nickname"
            shortAction
            value={nickname}
            onChange={(event) => setNickname(event.target.value)}
            error={problem ?? error?.text}
            action={
              <button className="button button--go" disabled={entering}>
                {label}
              </button>
            }
          />
        )}
      </form>
    </section>
  );
}
