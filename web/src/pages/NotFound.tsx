import { Link } from "react-router";
import { Notice } from "../components/Notice";
import { usePageTitle } from "../components/usePageTitle";

export function NotFound() {
  usePageTitle("Страница не найдена");
  return (
    <Notice
      title="Такой страницы нет"
      action={
        <Link className="button button--primary" to="/">
          На главную
        </Link>
      }
    >
      Проверьте адрес или начните с главной.
    </Notice>
  );
}
