/** Человек просил систему не двигать картинку: числа тоже не должны бежать. */
export const reducedMotion = () =>
  window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ?? false;

/** 0…1: быстро в начале, мягко в конце. */
export const easeOut = (part: number) => 1 - (1 - part) ** 3;
