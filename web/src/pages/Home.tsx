import { useRef, useState } from "react";
import { useNavigate } from "react-router";
import { api } from "../api/http";
import type { User } from "../api/types";
import { Field } from "../components/Field";
import { Row } from "../components/Row";
import { usePageTitle } from "../components/usePageTitle";
import { useSubmit } from "../components/useSubmit";
import { EXAMPLE } from "../demo";
import { useAppState, useClient } from "../game/context";
import { nicknameProblem } from "../text";

export function Home() {
  usePageTitle();
  const { user } = useAppState();
  return (
    <>
      <Row chain={EXAMPLE} label="Пример цепочки" />
      <section className="two">
        <div className="say">
          <h1>Киноигра для двоих</h1>
          <p>
            По очереди называйте фильм, где есть кто-то из предыдущего: актёр, режиссёр или
            композитор. На{"\u00a0"}ход 30{"\u00a0"}секунд.
          </p>
        </div>
        <div className="do">{user ? <PlayAs user={user} /> : <GuestForm />}</div>
      </section>
    </>
  );
}

function PlayAs({ user }: { user: User }) {
  const client = useClient();
  const { phase, invite } = useAppState();
  const navigate = useNavigate();
  const busy = phase.name === "playing";
  return (
    <>
      <span className="label">Ник</span>
      <div className="join">
        <span className="input">{user.nickname}</span>
        <button
          type="button"
          className="button button--go"
          onClick={() => {
            client.startSearch();
            navigate(busy ? "/game" : "/search");
          }}
        >
          {busy ? "Вернуться в игру" : "Найти соперника"}
        </button>
      </div>
      {!busy && (
        <div className="acts">
          <button
            type="button"
            className="button button--friend"
            onClick={() => {
              if (!invite) client.createInvite();
              navigate("/invite");
            }}
          >
            Играть с другом
          </button>
        </div>
      )}
    </>
  );
}

function GuestForm() {
  const client = useClient();
  const navigate = useNavigate();
  // Какой кнопкой отправлена форма. Enter в поле браузер считает нажатием первой.
  const withFriend = useRef(false);
  const [nickname, setNickname] = useState("");
  const [problem, setProblem] = useState<string | null>(null);
  const { busy, error, onSubmit } = useSubmit(async () => {
    const invalid = nicknameProblem(nickname);
    setProblem(invalid);
    if (invalid) return;
    client.signIn(await api.guest(nickname.trim()));
    if (withFriend.current) {
      client.createInvite();
      navigate("/invite");
    } else {
      client.startSearch();
      navigate("/search");
    }
  });
  return (
    <form onSubmit={onSubmit} noValidate>
      <Field
        label="Ник"
        name="nickname"
        autoComplete="nickname"
        value={nickname}
        onChange={(event) => setNickname(event.target.value)}
        error={problem ?? error?.text}
        action={
          <button
            className="button button--go"
            disabled={busy}
            onClick={() => (withFriend.current = false)}
          >
            {busy ? "Входим…" : "Найти соперника"}
          </button>
        }
      />
      <div className="acts">
        <button className="button button--friend" disabled={busy} onClick={() => (withFriend.current = true)}>
          Играть с другом
        </button>
      </div>
    </form>
  );
}
