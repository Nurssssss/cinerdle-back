/**
 * Человек ушёл с приглашения входить в аккаунт: запоминаем, куда его вернуть. Хранилище, а не
 * состояние страницы, потому что ссылка из письма открывается в новой вкладке.
 * Храним только код и сами строим из него путь: увести на чужой адрес отсюда нельзя.
 */
const KEY = "return_invite";
/** Дольше приглашение не живёт. */
const TTL_MS = 30 * 60_000;
const CODE = /^[a-z0-9]{12}$/;

const FLOW = [
  "/login",
  "/register",
  "/verify",
  "/forgot-password",
  "/reset-password",
  "/profile", // На телефоне гость попадает ко входу через профиль.
];
const inFlow = (path: string) => FLOW.includes(path);

function inviteCode(path: string) {
  const code = path.startsWith("/i/") ? path.slice(3).toLowerCase() : "";
  return CODE.test(code) ? code : null;
}

/** Вызывается при каждом переходе. Свернул с дороги ко входу: возвращать уже некуда. */
export function trackReturn(from: string, to: string) {
  const code = inviteCode(from);
  try {
    if (code && inFlow(to)) localStorage.setItem(KEY, JSON.stringify({ code, at: Date.now() }));
    else if (!inFlow(from) || !inFlow(to)) localStorage.removeItem(KEY);
  } catch {
    // Хранилище запрещено: после входа откроется главная.
  }
}

/** Куда вести после входа. */
export function afterSignIn(): string {
  try {
    const saved = JSON.parse(localStorage.getItem(KEY) ?? "null") as {
      code?: unknown;
      at?: unknown;
    } | null;
    const age = Date.now() - Number(saved?.at);
    if (typeof saved?.code === "string" && CODE.test(saved.code) && age >= 0 && age < TTL_MS) {
      return `/i/${saved.code}`;
    }
  } catch {
    // Испорченная запись или запрещённое хранилище.
  }
  return "/";
}
