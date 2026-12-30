import { render } from "@testing-library/react";
import { expect, test } from "vitest";
import { TwoSeats } from "./TwoSeats";

test("на пустом месте видно, что поиск идёт и сколько он длится", () => {
  const { container } = render(<TwoSeats nickname="Аня" waiting="Ищем соперника" seconds={65} />);
  expect(container.querySelector(".film--slot")?.textContent).toBe("Ищем соперника1:05");
  expect(container.querySelector(".film--slot .spinner")).not.toBeNull();
});
