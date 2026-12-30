import type { ChainItem } from "./api/types";

/**
 * Примеры цепочек на главной: настоящие фильмы и настоящие связи, а не данные игры.
 * Постеры лежат на TMDB. Если картинка исчезнет, на её месте будет название.
 */
const link = (id: number, name: string, profile_path: string) => [
  { id, name, role: "actor" as const, profile_path },
];
const film = (
  id: number,
  title: string,
  original_title: string,
  year: number,
  poster_path: string,
  links: ChainItem["links"] = [],
): ChainItem => ({
  movie: { id, title, original_title, year, poster_path },
  player_id: null,
  links,
});

const EXAMPLES: ChainItem[][] = [
  [
    film(597, "Титаник", "Titanic", 1997, "/r3sYKBtoNHPyS9vkaA8dJyh8grG.jpg"),
    film(
      27205,
      "Начало",
      "Inception",
      2010,
      "/piQXcdOGgv1O9HQ07pI0tnjkGJw.jpg",
      link(6193, "Леонардо Ди Каприо", "/wo2hJpn04vbtmh0B9utCFdsQhxM.jpg"),
    ),
    film(
      1124,
      "Престиж",
      "The Prestige",
      2006,
      "/cynfEpFBHGkdBIVpdnx8Od2TQNj.jpg",
      link(3895, "Майкл Кейн", "/bVZRMlpjTAO2pJK6v90buFgVbSW.jpg"),
    ),
    film(
      10138,
      "Железный человек 2",
      "Iron Man 2",
      2010,
      "/rT3JszXFT2C3iYJtXSSL4R0DkU7.jpg",
      link(1245, "Скарлетт Йоханссон", "/mjReG6rR7NPMEIWb1T4YWtV11ty.jpg"),
    ),
    film(
      10528,
      "Шерлок Холмс",
      "Sherlock Holmes",
      2009,
      "/lJos8orxIwxEVEK15SFuePKBfha.jpg",
      link(3223, "Роберт Дауни-мл.", "/5qHNjhtjMD4YWH3UP0rm4tKwxCL.jpg"),
    ),
  ],
  [
    film(
      454626,
      "Соник в кино",
      "Sonic the Hedgehog",
      2020,
      "/5VkEgD5YIJye87E1xX6NQ5BVaTc.jpg",
    ),
    film(
      310,
      "Брюс Всемогущий",
      "Bruce Almighty",
      2003,
      "/iOsOteWUYhd3bYxhWXzBXUccQ3U.jpg",
      link(206, "Джим Керри", "/y3U9QfPN6sJaGl6l68xjwWj28ig.jpg"),
    ),
    film(
      240832,
      "Люси",
      "Lucy",
      2014,
      "/x5oeAkujbFmdZuvxTbphiCKsLgb.jpg",
      link(192, "Морган Фримен", "/jPsLqiYGSofU4s6BjrxnefMfabb.jpg"),
    ),
    film(
      152601,
      "Она",
      "Her",
      2013,
      "/3Pnkt6NcB7Xc6cDftTBAF6gIzC6.jpg",
      link(1245, "Скарлетт Йоханссон", "/mjReG6rR7NPMEIWb1T4YWtV11ty.jpg"),
    ),
    film(
      98,
      "Гладиатор",
      "Gladiator",
      2000,
      "/1wjNqlfsuHNTXTpCt2ZOV2iPxaf.jpg",
      link(73421, "Хоакин Феникс", "/u38k3hQBDwNX0VA22aQceDp9Iyv.jpg"),
    ),
  ],
  [
    film(
      109424,
      "Капитан Филлипс",
      "Captain Phillips",
      2013,
      "/cQdA2jl9vHAUneCDpgP1aegBxwx.jpg",
    ),
    film(
      497,
      "Зелёная миля",
      "The Green Mile",
      1999,
      "/lHxe8t4B0CKv4DO0C0B4rsuiG95.jpg",
      link(31, "Том Хэнкс", "/oFvZoKI6lvU03n4YoNGAll9rkas.jpg"),
    ),
    film(
      8844,
      "Джуманджи",
      "Jumanji",
      1995,
      "/s5jCx2gd29X8JyFqjCsdQVJhIj2.jpg",
      link(5149, "Бонни Хант", "/tT9C6uLztgN8OxJULq6F9iEzqlA.jpg"),
    ),
    film(
      557,
      "Человек-паук",
      "Spider-Man",
      2002,
      "/uxNYgyfM9zeIQevvLON8zlPLocS.jpg",
      link(205, "Кирстен Данст", "/yhLKGjuiMMdbGnFrR8AREkCZcVF.jpg"),
    ),
    film(
      245891,
      "Джон Уик",
      "John Wick",
      2014,
      "/2hfeF2566IKZ30c1BAay0N2lxBr.jpg",
      link(5293, "Уиллем Дефо", "/ui8e4sgZAwMPi3hzEO53jyBJF9B.jpg"),
    ),
  ],
  [
    film(475557, "Джокер", "Joker", 2019, "/5itx9nz3gXWgoD2I1UdaqOrphYm.jpg"),
    film(
      398978,
      "Ирландец",
      "The Irishman",
      2019,
      "/4ZXfScDPpnTvPTHPT05ulDWqOfk.jpg",
      link(380, "Роберт Де Ниро", "/cT8htcckIuyI1Lqwt1CvD02ynTh.jpg"),
    ),
    film(
      242,
      "Крёстный отец 3",
      "The Godfather Part III",
      1990,
      "/b0kAYDl4NApOfzNWdlYzmXwujYU.jpg",
      link(1158, "Аль Пачино", "/pPJy6akbU5WPns6rqsX7ZBi7qG8.jpg"),
    ),
    film(
      1366,
      "Рокки",
      "Rocky",
      1976,
      "/7gtCLTReKHDySOnPduWwu6190pt.jpg",
      link(3094, "Талия Шайр", "/oktJmlLeyYKBCWPNjHskDwAfjct.jpg"),
    ),
    film(
      106,
      "Хищник",
      "Predator",
      1987,
      "/9mXkVw1BxmjagxjdIK3sbVQU841.jpg",
      link(1101, "Карл Уэзерс", "/9Tot1ywxTQA3vFCcAjyK6h9Dao3.jpg"),
    ),
  ],
  [
    film(263115, "Логан", "Logan", 2017, "/6FSoZ8mtEwPAO3k670G3yRaBpTK.jpg"),
    film(
      146233,
      "Пленницы",
      "Prisoners",
      2013,
      "/iBuJWQEJLOhsN40GiXM6lJyoklW.jpg",
      link(6968, "Хью Джекман", "/4Xujtewxqt6aU0Y81tsS9gkjizk.jpg"),
    ),
    film(
      242582,
      "Стрингер",
      "Nightcrawler",
      2014,
      "/be40RjPLLLkcn3AAkfYrJRv30gL.jpg",
      link(131, "Джейк Джилленхол", "/ct2Gh2sJSxd4yaMrSsqSt1HpIC3.jpg"),
    ),
    film(
      257211,
      "Стажёр",
      "The Intern",
      2015,
      "/WT7mDImTIHzFrtZunY9EGGwMty.jpg",
      link(14343, "Рене Руссо", "/yWPSqrv3nfPPKC6I2S0sRTWZ5Yi.jpg"),
    ),
    film(
      142,
      "Горбатая гора",
      "Brokeback Mountain",
      2005,
      "/nunI538UpO4xnNmpRAWmMQP93Y3.jpg",
      link(1813, "Энн Хэтэуэй", "/s6tflSD20MGz04ZR2R1lZvhmC4Y.jpg"),
    ),
  ],
  [
    film(228150, "Ярость", "Fury", 2014, "/r5OOBgK3eDTjmNDzRN6flNenTCE.jpg"),
    film(
      807,
      "Семь",
      "Se7en",
      1995,
      "/1e7WmKXLo6xqibkYBwwGWOcF43E.jpg",
      link(287, "Брэд Питт", "/aaqbRmiOMSs392Tpkfs3mSW4eKg.jpg"),
    ),
    film(
      310,
      "Брюс Всемогущий",
      "Bruce Almighty",
      2003,
      "/iOsOteWUYhd3bYxhWXzBXUccQ3U.jpg",
      link(192, "Морган Фримен", "/jPsLqiYGSofU4s6BjrxnefMfabb.jpg"),
    ),
    film(
      8467,
      "Тупой и ещё тупее",
      "Dumb and Dumber",
      1994,
      "/ciLqMDkjL2wJFXo07mmVC3TfnhJ.jpg",
      link(206, "Джим Керри", "/y3U9QfPN6sJaGl6l68xjwWj28ig.jpg"),
    ),
    film(
      286217,
      "Марсианин",
      "The Martian",
      2015,
      "/6U19srkH4wI6taluviXbVaIpsau.jpg",
      link(8447, "Джефф Дэниелс", "/r0mkZJZnTSJO3HJRsMW5HtszxE8.jpg"),
    ),
  ],
];

/** При каждом открытии сайта пример другой. */
export const EXAMPLE = EXAMPLES[Math.floor(Math.random() * EXAMPLES.length)]!;
