import { m } from "$lib/paraglide/messages.js";

export type TerminalInputError = {
  kind: "send" | "text";
  message: string;
  // A disconnected send may have reached the PTY before the socket dropped.
  // Keep that uncertainty independent from later send failures.
  uncertain?: boolean;
};

// Known browser errors retain semantic identity, not a captured translation.
// Arbitrary server error text is preserved verbatim.
export function createTerminalInputError() {
  return {
    capture(
      message: string,
      previous: TerminalInputError = { kind: "text", message: "" },
    ): TerminalInputError {
      if (message === m.relay_sent_input_uncertain())
        return { ...previous, uncertain: true };
      return { kind: "text", message, uncertain: previous.uncertain };
    },
    render(error: TerminalInputError): string {
      const messages: string[] = [];
      if (error.uncertain) messages.push(m.relay_sent_input_uncertain());
      if (error.kind === "send")
        messages.push(m.s4_terminal_input_send_error());
      else if (error.message) messages.push(error.message);
      return messages.join(" ");
    },
    sent(sent: boolean, error: TerminalInputError): TerminalInputError {
      if (!sent)
        return { kind: "send", message: "", uncertain: error.uncertain };
      // Only a matching send error is cleared by a later successful input.
      // Uncertainty and unrelated terminal errors remain intact.
      return error.kind === "send"
        ? { kind: "text", message: "", uncertain: error.uncertain }
        : error;
    },
    clearUncertain(error: TerminalInputError): TerminalInputError {
      if (!error.uncertain) return error;
      return { ...error, uncertain: false };
    },
  };
}
