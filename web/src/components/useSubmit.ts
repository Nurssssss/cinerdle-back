import { useState, type FormEvent } from "react";
import { ApiError, errorText } from "../api/http";

/** Отправка формы: блокирует повтор и раскладывает ошибку на код и текст. */
export function useSubmit(action: () => Promise<void>) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ code: string; text: string } | null>(null);

  async function run() {
    if (busy) return;
    setBusy(true);
    setError(null);
    try {
      await action();
    } catch (cause) {
      const code = cause instanceof ApiError ? cause.code : "internal";
      setError({ code, text: errorText(cause) });
    } finally {
      setBusy(false);
    }
  }

  return {
    busy,
    error,
    onSubmit: (event: FormEvent) => {
      event.preventDefault();
      void run();
    },
  };
}
