/** @jest-environment jsdom */
import React from "react";
import { act, render, screen } from "@testing-library/react";

// Safari before 16.4 fails to parse the chunk (regex lookbehind).
jest.mock("../AssistantMarkdown", () => {
  throw new SyntaxError("Invalid regular expression: invalid group specifier name");
});

import { AssistantRichText } from "../AssistantRichText";

it("shows the answer as plain text when the browser cannot run the markdown code", async () => {
  render(<AssistantRichText content="Sales are **up** today" />);
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
  expect(screen.getByText("Sales are up today")).toBeInTheDocument();
});
