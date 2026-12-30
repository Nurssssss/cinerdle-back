import { useState } from "react";
import { Link, useLocation, useNavigate } from "react-router";
import { api } from "../api/http";
import { Field } from "../components/Field";
import { Notice } from "../components/Notice";
import { usePageTitle } from "../components/usePageTitle";
import { useSubmit } from "../components/useSubmit";
import { useClient } from "../game/context";
import { afterSignIn } from "../returnInvite";
import { passwordProblem } from "../text";
import { emailProblem, FormError } from "./Auth";

export function ForgotPassword() {
  usePageTitle("Восстановление пароля");
  const { state } = useLocation() as { state: { email?: string } | null };
  const [email, setEmail] = useState(state?.email ?? "");
  const [problem, setProblem] = useState<string | null>(null);
  const [sentTo, setSentTo] = useState<string | null>(null);
  const { busy, error, onSubmit } = useSubmit(async () => {
    const invalid = emailProblem(email);
    setProblem(invalid);
    if (invalid) return;
    await api.forgotPassword(email.trim());
    setSentTo(email.trim());
  });

  return (
    <section className="panel">
      <h1>{sentTo ? "Проверьте почту" : "Восстановите пароль"}</h1>
      {/* Сервер намеренно не говорит, есть ли аккаунт с такой почтой. */}
      <p role="status">
        {sentTo
          ? `Если аккаунт с почтой ${sentTo} есть, письмо придёт. Не пришло: проверьте спам и прошлое письмо, ссылка из него действует 30 минут.`
          : "Пришлём ссылку, по которой можно задать новый пароль."}
      </p>
      {!sentTo && (
        <form className="form" onSubmit={onSubmit} noValidate>
          <Field
            label="Почта"
            type="email"
            name="email"
            autoComplete="username"
            value={email}
            onChange={(event) => setEmail(event.target.value)}
            error={problem}
          />
          {error && <FormError>{error.text}</FormError>}
          <button className="button button--primary" disabled={busy}>
            {busy ? "Отправляем…" : "Прислать ссылку"}
          </button>
        </form>
      )}
      <p>
        {sentTo ? "Сменили пароль?" : "Вспомнили пароль?"} <Link to="/login">Войдите</Link>
      </p>
    </section>
  );
}

export function ResetPassword({ token }: { token: string | null }) {
  usePageTitle("Новый пароль");
  const client = useClient();
  const navigate = useNavigate();
  const [password, setPassword] = useState("");
  const [problem, setProblem] = useState<string | null>(null);
  const { busy, error, onSubmit } = useSubmit(async () => {
    const invalid = passwordProblem(password);
    setProblem(invalid);
    if (invalid || !token) return;
    client.signIn(await api.resetPassword({ token, password }));
    navigate(afterSignIn(), { replace: true });
  });

  if (!token || error?.code === "reset_invalid") {
    return (
      <Notice
        title="Ссылка не подошла"
        action={
          <Link className="button button--primary" to="/forgot-password">
            Запросить новую
          </Link>
        }
      >
        Она действует 30 минут и только один раз, а новое письмо отменяет прежнюю.
      </Notice>
    );
  }
  return (
    <section className="panel">
      <h1>Придумайте новый пароль</h1>
      <p>После этого вы войдёте здесь, а на других устройствах придётся войти заново.</p>
      <form className="form" onSubmit={onSubmit} noValidate>
        <Field
          label="Новый пароль"
          type="password"
          name="password"
          autoComplete="new-password"
          hint="Не короче 8 символов."
          value={password}
          onChange={(event) => setPassword(event.target.value)}
          error={problem}
        />
        {error && <FormError>{error.text}</FormError>}
        <button className="button button--primary" disabled={busy}>
          {busy ? "Сохраняем…" : "Сохранить пароль"}
        </button>
      </form>
    </section>
  );
}
