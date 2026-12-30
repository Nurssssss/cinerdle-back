import { describe, expect, it } from "vitest";
import type { ChainItem, Person, Role } from "../api/types";
import { movie } from "../test/fixtures";
import { linkSummary, personLabel, usedUp } from "./links";

const person = (id: number, role: Role = "actor", name = `Человек ${id}`): Person => ({
  id,
  name,
  role,
  profile_path: null,
});
const item = (id: number, links: Person[]): ChainItem => ({
  movie: movie(id),
  player_id: links.length ? "me" : null,
  links,
});
const nolan = person(1, "director", "Кристофер Нолан");
const zimmer = person(2, "composer", "Ханс Циммер");
const caine = person(3, "actor", "Майкл Кейн");

describe("подпись в скобке", () => {
  it("роль пишется всем, кроме актёров", () => {
    expect(personLabel(caine)).toBe("Майкл Кейн");
    expect(personLabel(nolan)).toBe("Кристофер Нолан, режиссёр");
    expect(personLabel(zimmer)).toBe("Ханс Циммер, композитор");
  });
  it("«мл.» не отрывается от фамилии", () => {
    expect(personLabel(person(4, "actor", "Роберт Дауни мл."))).toBe("Роберт Дауни\u00a0мл.");
    expect(personLabel(person(4, "actor", "Роберт Дауни-мл."))).toBe("Роберт Дауни-\u2060мл.");
  });
});

describe("исчерпавшие предел", () => {
  it("последние сначала, внутри хода от главного", () => {
    const at = (who: Person, uses: number) => ({ ...who, uses });
    const chain = [
      item(1, []),
      item(2, [at(caine, 4)]),
      item(3, [at(nolan, 4), at(person(5), 1), at(zimmer, 4)]),
    ];
    expect(usedUp(chain, 4).map(({ id }) => id)).toEqual([nolan.id, zimmer.id, caine.id]);
  });
});

describe("строка слева", () => {
  it("один общий", () => {
    expect(linkSummary([nolan])).toBe("Связь: Кристофер Нолан, режиссёр.");
  });
  it("порядок сервера сохраняется", () => {
    expect(linkSummary([nolan, caine, zimmer])).toBe(
      "Связь: Кристофер Нолан, режиссёр; Майкл Кейн; Ханс Циммер, композитор.",
    );
  });
  it("длинный список сокращается", () => {
    const many = [1, 2, 3, 4, 5, 6].map((id) => person(id));
    expect(linkSummary(many)).toBe(
      "Связь: Человек 1; Человек 2; Человек 3 и ещё 3.",
    );
  });
  it("имя с точкой на конце не даёт двух точек, без общих строка пустая", () => {
    const downey = person(4, "actor", "Роберт Дауни мл.");
    expect(linkSummary([downey])).toBe("Связь: Роберт Дауни\u00a0мл.");
    expect(linkSummary([])).toBe("");
  });
});
