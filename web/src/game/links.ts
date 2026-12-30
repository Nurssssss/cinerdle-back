import type { ChainItem, Person } from "../api/types";
import { ROLE_NAMES } from "../text";

/** «Дауни-мл.» и «Дауни мл.» не должны рваться на две строки. */
export const wholeName = (name: string) =>
  name.replace(/-(мл|ст)(?=\.|$)/, "-\u2060$1").replace(/ (мл|ст)\./, "\u00a0$1.");

/** Имя в тексте. Актёров большинство, поэтому роль пишем только остальным. */
export function personLabel({ name, role }: Person) {
  const whole = wholeName(name);
  return role === "actor" ? whole : `${whole}, ${ROLE_NAMES[role] ?? role}`;
}

/** Кто исчерпал предел и больше не может связать фильмы. Последние сначала. */
export function usedUp(chain: ChainItem[], limit: number): Person[] {
  return [...chain].reverse().flatMap(({ links }) => links.filter(({ uses = 0 }) => uses >= limit));
}

const NAMES_SHOWN = 3;

/** Кто связал два фильма, одной строкой. Первым идёт главный. */
export function linkSummary(links: Person[]) {
  if (links.length === 0) return "";
  const names = links.slice(0, NAMES_SHOWN).map(personLabel).join("; ");
  const rest = links.length - NAMES_SHOWN;
  return sentence(`Связь: ${names}${rest > 0 ? ` и ещё ${rest}` : ""}`);
}

const sentence = (text: string) => (text.endsWith(".") ? text : `${text}.`);
