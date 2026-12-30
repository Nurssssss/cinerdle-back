import type { InviteInfo, Movie, User } from "./types";

/** Ошибка запроса с текстом, который можно показать человеку. */
export class ApiError extends Error {
  constructor(
    readonly code: string,
    message: string,
    readonly status: number,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

const INTERNAL = "На сервере произошла ошибка. Повторите чуть позже.";
const TEXTS: Record<string, string> = {
  internal: INTERNAL,
  code_invalid:
    "Код не подошёл. Проверьте цифры из письма и вводите их в том же браузере, где начали регистрацию.",
  code_expired: "Код устарел. Запросите новый.",
  reset_invalid: "Ссылка не подошла. Запросите новую.",
  invite_not_found: "Ссылка больше не действует.",
  invalid_credentials: "Почта или пароль не подошли.",
  email_taken: "Аккаунт с этой почтой уже есть. Войдите в него.",
  nickname_taken: "Этот ник занят. Выберите другой.",
  rate_limited: "Слишком много попыток. Подождите немного и повторите.",
  tmdb_unavailable: "База фильмов сейчас не отвечает. Повторите поиск.",
  email_unavailable: "Письмо не отправлено: почта сейчас недоступна. Повторите позже.",
  unauthorized: "Сессия закончилась. Войдите снова.",
};

type Options = { method?: string; body?: unknown; signal?: AbortSignal };

export async function request<T>(path: string, options: Options = {}): Promise<T> {
  let response: Response;
  let text: string;
  try {
    response = await fetch(`/api/v1${path}`, {
      method: options.method ?? "GET",
      headers: options.body === undefined ? undefined : { "Content-Type": "application/json" },
      body: options.body === undefined ? undefined : JSON.stringify(options.body),
      signal: options.signal,
    });
    text = await response.text();
  } catch (cause) {
    if (options.signal?.aborted) throw cause;
    throw new ApiError("network", "Нет связи с сервером. Проверьте интернет и повторите.", 0);
  }

  let data: unknown = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    // Не JSON: например, страница ошибки прокси.
    throw new ApiError("internal", INTERNAL, response.status);
  }
  if (response.ok) return data as T;

  const error = (data as { error?: { code?: string; message?: string } } | null)?.error;
  const code = error?.code ?? "internal";
  throw new ApiError(code, TEXTS[code] ?? error?.message ?? INTERNAL, response.status);
}

export const isUnauthorized = (error: unknown) =>
  error instanceof ApiError && error.code === "unauthorized";

export const errorText = (error: unknown) =>
  error instanceof ApiError ? error.message : INTERNAL;

type UserResponse = { user: User };
const post = <T>(path: string, body?: unknown) => request<T>(path, { method: "POST", body });

export const api = {
  me: () => request<UserResponse>("/me").then((r) => r.user),
  guest: (nickname: string) => post<UserResponse>("/auth/guest", { nickname }).then((r) => r.user),
  register: (body: { email: string; password: string; nickname: string }) =>
    post<{ email: string }>("/auth/register", body),
  resend: (email: string) => post<{ email: string }>("/auth/resend", { email }),
  verify: (body: { email: string; code: string }) =>
    post<UserResponse>("/auth/verify", body).then((r) => r.user),
  login: (body: { email: string; password: string }) =>
    post<UserResponse>("/auth/login", body).then((r) => r.user),
  forgotPassword: (email: string) => post<{ email: string }>("/auth/password/forgot", { email }),
  resetPassword: (body: { token: string; password: string }) =>
    post<UserResponse>("/auth/password/reset", body).then((r) => r.user),
  invite: (code: string, signal: AbortSignal) =>
    request<{ invite: InviteInfo }>(`/invites/${encodeURIComponent(code)}`, { signal }).then(
      (r) => r.invite,
    ),
  logout: () => post<null>("/auth/logout"),
  rename: (nickname: string) =>
    request<UserResponse>("/me", { method: "PATCH", body: { nickname } }).then((r) => r.user),
  searchMovies: (query: string, signal: AbortSignal) =>
    request<{ movies: Movie[] | null }>(`/movies/search?q=${encodeURIComponent(query)}`, {
      signal,
    }).then((r) => r.movies ?? []),
};
