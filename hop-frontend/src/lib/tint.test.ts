import { expect, it } from "vitest";
import { initial } from "./tint";

it("the initial is a whole character, an emoji too", () => {
  expect(["calendar", " uber", "📅 Calendar", ""].map(initial)).toEqual(["C", "U", "📅", "?"]);
});
