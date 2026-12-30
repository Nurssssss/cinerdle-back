import { useEffect, useState, type ReactNode } from "react";
import { Link, Navigate, Outlet, useLocation, useNavigate } from "react-router";
import { api } from "../api/http";
import { Field } from "../components/Field";
import { Notice } from "../components/Notice";
import { usePageTitle } from "../components/usePageTitle";
import { useSubmit } from "../components/useSubmit";
import { useAppState, useClient } from "../game/context";
import { afterSignIn } from "../returnInvite";
import { nicknameProblem, passwordProblem } from "../text";

const RESEND_PAUSE_S = 30;

/** Во время игры менять сессию нельзя: игрок потерял бы партию. Вошедшего отсюда уводим на главную или к приглашению, в том числе сразу после входа. */
export function AuthGate() {
  const { user, phase } = useAppState();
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
        Войти или создать аккаунт можно после неё.
      </Notice>
    );
  }
  if (user && !user.is_guest) return <Navigate to={afterSignIn()} replace />;
  return <Outlet />;
}

/** Лимитов два: на адрес сети (до 30 секунд) и на почту (до 12 минут), код ошибки общий. */
const letterErrorText = ({ code, text }: { code: string; text: string }) =>
  code === "rate_limited"
    ? "Слишком много запросов кода. Повторите позже: ждать придётся до 12 минут."
    : text;

export const emailProblem = (value: string) =>
  /^\S+@\S+\.\S+$/.test(value.trim()) ? null : "Проверьте адрес почты.";

export function FormError({ children }: { children: ReactNode }) {
  return (
    <p className="error" role="alert">
      {children}
    </p>
  );
}

export function Register() {
  usePageTitle("Регистрация");
  const { user } = useAppState();
  const navigate = useNavigate();
  const [email, setEmail] = useState("");
  const [nickname, setNickname] = useState(user?.nickname ?? "");
  const [password, setPassword] = useState("");
  const [checked, setChecked] = useState(false);
  const problems = {
    email: emailProblem(email),
    nickname: nicknameProblem(nickname),
    password: passwordProblem(password),
  };
  const { busy, error, onSubmit } = useSubmit(async () => {
    setChecked(true);
    if (problems.email || problems.nickname || problems.password) return;
    const response = await api.register({
      email: email.trim(),
      nickname: nickname.trim(),
      password,
    });
    navigate("/verify", { state: { email: response.email } });
  });
  const own = (code: string) => (error?.code === code ? error.text : null);
  const known = error?.code === "email_taken" || error?.code === "nickname_taken";

  return (
    <section className="panel">
      <h1>Создайте аккаунт</h1>
      <p>
        {user?.is_guest
          ? "Ваши победы и поражения перейдут в аккаунт."
          : "В аккаунте сохраняются победы и поражения."}
      </p>
      <form className="form" onSubmit={onSubmit} noValidate>
        <Field
          label="Почта"
          type="email"
          name="email"
          autoComplete="email"
          hint="Пришлём код для подтверждения."
          value={email}
          onChange={(event) => setEmail(event.target.value)}
          error={(checked && problems.email) || own("email_taken")}
        />
        <Field
          label="Ник"
          name="nickname"
          autoComplete="nickname"
          hint="От 2 до 20 символов."
          value={nickname}
          onChange={(event) => setNickname(event.target.value)}
          error={(checked && problems.nickname) || own("nickname_taken")}
        />
        <Field
          label="Пароль"
          type="password"
          name="password"
          autoComplete="new-password"
          hint="Не короче 8 символов."
          value={password}
          onChange={(event) => setPassword(event.target.value)}
          error={checked ? problems.password : null}
        />
        {error && !known && <FormError>{letterErrorText(error)}</FormError>}
        <button className="button button--primary" disabled={busy}>
          {busy ? "Отправляем код…" : "Получить код"}
        </button>
      </form>
      <p>
        Уже есть аккаунт? <Link to="/login">Войдите</Link>
      </p>
    </section>
  );
}

export function Verify() {
  usePageTitle("Код из письма");
  const client = useClient();
  // Почта приходит с экрана регистрации и переживает обновление страницы.
  const { state } = useLocation() as { state: { email?: string } | null };
  const sentTo = state?.email;
  const [typed, setTyped] = useState("");
  const [code, setCode] = useState("");
  const [problem, setProblem] = useState<{ email?: string | null; code?: string | null }>({});
  const [wait, setWait] = useState(sentTo ? RESEND_PAUSE_S : 0);
  const [resent, setResent] = useState(false);
  const email = sentTo ?? typed.trim();

  useEffect(() => {
    if (wait === 0) return;
    const timer = setTimeout(() => setWait(wait - 1), 1000);
    return () => clearTimeout(timer);
  }, [wait]);

  const { busy, error, onSubmit } = useSubmit(async () => {
    const found = {
      email: emailProblem(email),
      code: /^\d{6}$/.test(code) ? null : "В коде 6 цифр.",
    };
    setProblem(found);
    if (found.email || found.code) return;
    client.signIn(await api.verify({ email, code }));
  });

  const resend = useSubmit(async () => {
    const found = { email: emailProblem(email) };
    setProblem(found);
    if (found.email) return;
    setResent(false);
    await api.resend(email);
    setCode("");
    setResent(true);
    setWait(RESEND_PAUSE_S);
  });

  return (
    <section className="panel">
      <h1>Введите код из письма</h1>
      {sentTo ? (
        <p>Отправили 6 цифр на {sentTo}. Код действует 15 минут. Проверьте и папку «Спам».</p>
      ) : (
        <p>Укажите почту, с которой регистрировались, и код из письма.</p>
      )}
      <form className="form" onSubmit={onSubmit} noValidate>
        {!sentTo && (
          <Field
            label="Почта"
            type="email"
            name="email"
            autoComplete="email"
            value={typed}
            onChange={(event) => setTyped(event.target.value)}
            error={problem.email}
          />
        )}
        <Field
          label="Код"
          name="code"
          inputMode="numeric"
          autoComplete="one-time-code"
          value={code}
          onChange={(event) => setCode(event.target.value.replace(/\D/g, "").slice(0, 6))}
          error={problem.code ?? error?.text}
        />
        <button className="button button--primary" disabled={busy}>
          {busy ? "Проверяем…" : "Подтвердить почту"}
        </button>
      </form>
      <form className="resend" onSubmit={resend.onSubmit} noValidate>
        <button className="button" disabled={resend.busy || wait > 0}>
          {wait > 0 ? `Новый код через ${wait} с` : "Отправить новый код"}
        </button>
        {resend.error && <FormError>{letterErrorText(resend.error)}</FormError>}
        {/* Сервер намеренно не говорит, есть ли заявка с такой почтой. */}
        <p role="status">
          {resent &&
            "Если эта почта ждёт подтверждения, новый код уже отправлен. Письмо приходит, только если регистрация начата в этом браузере."}
        </p>
      </form>
      <p>
        Ошиблись в адресе? <Link to="/register">Заполните регистрацию ещё раз</Link>
      </p>
    </section>
  );
}

export function Login() {
  usePageTitle("Вход");
  const client = useClient();
  const { user } = useAppState();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const { busy, error, onSubmit } = useSubmit(async () => {
    client.signIn(await api.login({ email: email.trim(), password }));
  });
  return (
    <section className="panel">
      <h1>Войдите в аккаунт</h1>
      {user?.is_guest && user.wins + user.losses > 0 && (
        <p>
          Гостевые победы и поражения не перейдут в другой аккаунт. Чтобы их сохранить,{" "}
          <Link to="/register">создайте новый</Link>.
        </p>
      )}
      <form className="form" onSubmit={onSubmit}>
        <Field
          label="Почта"
          type="email"
          name="email"
          autoComplete="username"
          required
          value={email}
          onChange={(event) => setEmail(event.target.value)}
        />
        <Field
          label="Пароль"
          type="password"
          name="password"
          autoComplete="current-password"
          required
          value={password}
          onChange={(event) => setPassword(event.target.value)}
        />
        {error && <FormError>{error.text}</FormError>}
        <button className="button button--primary" disabled={busy}>
          {busy ? "Входим…" : "Войти"}
        </button>
      </form>
      <p>
        <Link to="/forgot-password" state={{ email: email.trim() }}>
          Забыли пароль?
        </Link>
      </p>
      <p>
        Нет аккаунта? <Link to="/register">Создайте</Link>
      </p>
    </section>
  );
}
