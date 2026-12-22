import { expect, it } from "vitest";
import { isMarker, turnName, turnNote } from "./turnname";

it("names turns by their own number, not the checkpoint's", () => {
  expect(turnName({ seq: 3, label: "turn 2 · Add reminders" })).toBe("Turn 2");
  expect(turnNote({ label: "turn 2 · Add reminders" })).toBe("Add reminders");
  expect(turnName({ seq: 1, label: "start" })).toBe("Baseline");
  expect(turnName({ seq: 4, label: "before restore to 2" })).toBe("Before restore");
  expect(turnName({ seq: 5, label: "" })).toBe("Checkpoint 5");
  expect(isMarker({ label: "start" })).toBe(true);
  expect(isMarker({ label: "turn 1" })).toBe(false);
});
