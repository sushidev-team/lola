import { expect, it } from "vitest";
import { middleParts } from "./middletruncate";

it("keeps the end of a long name whole and loses nothing", () => {
  expect(middleParts("main")).toEqual({ head: "main", tail: "" });
  expect(middleParts("feature/export-limits")).toEqual({ head: "feature", tail: "/export-limits" });
  for (const name of ["lola/nor-402-show-due-dates", "averyveryverylongsinglewordname"]) {
    const { head, tail } = middleParts(name);
    expect(head + tail).toBe(name);
    expect(tail.length).toBeGreaterThan(3);
  }
});
