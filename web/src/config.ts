/** Рабочее название. Меняется только здесь: index.html получает его при сборке. */
export const APP_NAME = "Киногик";
export const APP_DESCRIPTION =
  "Игра на двоих: по очереди называйте фильмы, связанные общим актёром, режиссёром или композитором. 30 секунд на ход.";

export const MIN_QUERY = 2;
export const SEARCH_DEBOUNCE_MS = 150;
export const LOW_TIME_MS = 10_000;
/** Сколько даёт «+15 секунд» и сколько открыто окно для блока: числа из контракта. */
export const TIME_BONUS_MS = 15_000;
export const BLOCK_WINDOW_MS = 10_000;
