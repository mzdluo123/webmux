import { expect, test } from "vite-plus/test";
import { m } from "../src/lib/paraglide/messages.js";
import { createTerminalInputError } from "../src/hooks/terminal/terminal-input-error";

test("preserves uncertainty across a failed send and later success", () => {
  const inputError = createTerminalInputError();
  let error = inputError.capture(m.relay_sent_input_uncertain());

  error = inputError.sent(false, error);
  expect(inputError.render(error)).toContain(m.relay_sent_input_uncertain());

  error = inputError.sent(true, error);
  expect(inputError.render(error)).toBe(m.relay_sent_input_uncertain());

  error = inputError.clearUncertain(error);
  expect(inputError.render(error)).toBe("");
});
