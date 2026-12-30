import { afterEach, describe, expect, it } from "vitest";
import { searchCatalog, setCatalog } from "./catalog";

const titles = (query: string) =>
  searchCatalog(query).map(({ title }) => title);

describe("поиск в браузере", () => {
  afterEach(() => setCatalog([]));

  it("точное название первым, потом по известности; без «ё», дефисов и регистра", () => {
    setCatalog([
      [
        1,
        "Человек-паук: Нет пути домой",
        "Spider-Man: No Way Home",
        2021,
        "/a.jpg",
      ],
      [2, "Человек-паук", "Spider-Man", 2002, "/b.jpg"],
      [3, "Тёмный рыцарь", "The Dark Knight", 2008, ""],
      [4, "Новый Человек-паук", "The Amazing Spider-Man", 2012, "/c.jpg"],
    ]);
    expect(titles("человек паук")).toEqual([
      "Человек-паук",
      "Человек-паук: Нет пути домой",
      "Новый Человек-паук",
    ]);
    expect(titles("темный рыц")).toEqual(["Тёмный рыцарь"]);
    expect(titles("dark kn")).toEqual(["Тёмный рыцарь"]);
    expect(titles("паук домой")).toEqual(["Человек-паук: Нет пути домой"]);
    expect(titles("ыцарь")).toEqual([]);
    expect(searchCatalog("рыцарь")[0]).toEqual({
      id: 3,
      title: "Тёмный рыцарь",
      original_title: "The Dark Knight",
      year: 2008,
      poster_path: null,
    });
  });

  it("пустой список и запрос из одних знаков ничего не находят", () => {
    expect(titles("тор")).toEqual([]);
    setCatalog([[1, "Тор", "Thor", 2011, ""]]);
    expect(titles("--")).toEqual([]);
  });
});
