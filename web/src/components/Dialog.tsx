import { useEffect, useId, useRef, type ReactNode } from "react";

type Props = {
  title: string;
  children: ReactNode;
  /** Кнопки. close закрывает окно и возвращает фокус туда, откуда его открыли. */
  actions: (close: () => void) => ReactNode;
  onClose: () => void;
};

/** Окно поверх страницы. Esc закрывает. Фокус получает кнопка с data-autofocus. */
export function Dialog({ title, children, actions, onClose }: Props) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    dialog.querySelector<HTMLElement>("[data-autofocus]")?.focus();
    return () => dialog.close();
  }, []);
  return (
    <dialog
      ref={ref}
      className="dialog"
      aria-labelledby={id}
      // Событие приходит с опозданием: если окно успели открыть снова, оно уже не о нём.
      onClose={() => ref.current?.open || onClose()}
    >
      <h2 id={id}>{title}</h2>
      {children}
      <div className="acts">{actions(() => ref.current?.close())}</div>
    </dialog>
  );
}
