import type { Role } from "./api/types";

const rules = new Intl.PluralRules("ru");

/** plural(2, "фильм", "фильма", "фильмов") → "2 фильма" */
export function plural(n: number, one: string, few: string, many: string) {
  const form = rules.select(n);
  return `${n} ${form === "one" ? one : form === "few" ? few : many}`;
}

export const ROLE_NAMES: Record<Role, string> = {
  actor: "актёр",
  director: "режиссёр",
  composer: "композитор",
};

/** Говорим до игры, чтобы поражение за уход не стало неожиданностью. */
export const STAY_HERE = "Во время партии не сворачивайте игру и не уходите на другую вкладку: за это поражение.";

export function nicknameProblem(value: string) {
  const length = [...value.trim()].length;
  return length < 2 || length > 20 ? "Ник должен быть от 2 до 20 символов." : null;
}

export function passwordProblem(value: string) {
  const bytes = new TextEncoder().encode(value).length;
  if (bytes < 8) return "Пароль слишком короткий: нужно хотя бы 8 символов.";
  // Кириллица занимает по два байта, поэтому говорим о длине без точного числа.
  if (bytes > 72) return "Пароль слишком длинный. Сократите его.";
  return null;
}
