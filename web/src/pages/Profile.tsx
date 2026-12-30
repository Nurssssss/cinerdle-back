import { useEffect, useState } from "react";
import { Link, Navigate } from "react-router";
import { api, errorText, isUnauthorized } from "../api/http";
import type { User } from "../api/types";
import { Dialog } from "../components/Dialog";
import { Field } from "../components/Field";
import { usePageTitle } from "../components/usePageTitle";
import { useSubmit } from "../components/useSubmit";
import { useAppState, useClient } from "../game/context";
import { nicknameProblem } from "../text";

export function Profile() {
  const { user } = useAppState();
  if (!user) return <Navigate to="/" replace />;
  return <Details user={user} key={user.id} />;
}

function Details({ user }: { user: User }) {
  usePageTitle("Профиль");
  const client = useClient();
  const { phase, awaitedGames } = useAppState();
  useEffect(() => void client.refreshUser(), [client]);

  return (
    <div className="two">
      <section className="say">
        <h1>{user.nickname}</h1>
        <p>
          {user.is_guest
            ? "Вы играете как гость. Чтобы победы и рейтинг сохранились, создайте аккаунт."
            : user.email}
        </p>
        <dl className="stats">
          <div className="stats__item">
            <dt>Рейтинг</dt>
            <dd>{user.rating}</dd>
          </div>
          {user.wins + user.losses > 0 && (
            <>
              <div className="stats__item">
                <dt>Победы</dt>
                <dd>{user.wins}</dd>
              </div>
              <div className="stats__item">
                <dt>Поражения</dt>
                <dd>{user.losses}</dd>
              </div>
            </>
          )}
        </dl>
        {user.wins + user.losses === 0 && awaitedGames === null && (
          <p>Побед и поражений пока нет.</p>
        )}
        <div role="status">
          {awaitedGames !== null && <p>Последняя игра ещё записывается, счёт скоро обновится.</p>}
        </div>
      </section>
      <section className="do">
        <Rename user={user} />
        {phase.name === "playing" ? (
          <p className="lead">Выйти можно после игры.</p>
        ) : (
          <SignOut user={user} />
        )}
      </section>
    </div>
  );
}

function Rename({ user }: { user: User }) {
  const client = useClient();
  const [nickname, setNickname] = useState(user.nickname);
  const [problem, setProblem] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const { busy, error, onSubmit } = useSubmit(async () => {
    setSaved(false);
    const invalid = nicknameProblem(nickname);
    setProblem(invalid);
    if (invalid) return;
    try {
      const updated = await api.rename(nickname.trim());
      client.updateUser(updated);
      setNickname(updated.nickname);
      setSaved(true);
    } catch (cause) {
      if (isUnauthorized(cause)) client.sessionLost();
      throw cause;
    }
  });
  return (
    <form onSubmit={onSubmit} noValidate>
      <Field
        label="Ник"
        name="nickname"
        autoComplete="nickname"
        value={nickname}
        onChange={(event) => {
          setNickname(event.target.value);
          setSaved(false);
        }}
        error={problem ?? error?.text}
        shortAction
        action={
          <button className="button" disabled={busy || nickname.trim() === user.nickname}>
            {busy ? "Сохраняем…" : "Сохранить"}
          </button>
        }
      />
      <p className="field__hint" role="status">
        {saved ? "Ник сохранён." : ""}
      </p>
    </form>
  );
}

function SignOut({ user }: { user: User }) {
  const client = useClient();
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function signOut() {
    setBusy(true);
    setError(null);
    try {
      await client.signOut();
    } catch (cause) {
      setError(errorText(cause));
      setBusy(false);
    }
  }

  return (
    <>
      <div className="acts">
        {user.is_guest && (
          <>
            <Link className="button button--primary" to="/register">
              Создать аккаунт
            </Link>
            <Link className="button" to="/login">
              Войти
            </Link>
          </>
        )}
        <button
          type="button"
          className="button button--danger-soft"
          disabled={busy}
          onClick={() => (user.is_guest ? setAsking(true) : void signOut())}
        >
          Выйти
        </button>
      </div>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {asking && (
        <Dialog
          title="Выйти?"
          onClose={() => setAsking(false)}
          actions={(close) => (
            <>
              <button
                type="button"
                className="button button--danger"
                onClick={() => {
                  close();
                  void signOut();
                }}
              >
                Да, выйти
              </button>
              <button
                type="button"
                className="button button--primary"
                data-autofocus
                onClick={close}
              >
                Остаться
              </button>
            </>
          )}
        >
          <p className="soft">Вернуться к этому гостю и его счёту не получится.</p>
        </Dialog>
      )}
    </>
  );
}
