/** @jest-environment jsdom */
import React from "react";
import { render, screen } from "@testing-library/react";
import { MarketingPipelineStrip } from "./MarketingPipelineStrip";

const base = {
  t: (key: string) => key,
  conceptsCount: 1,
  readyCount: 1,
  handledCount: 0,
  isExample: false,
};

it("does not promise AI on an install without a model", () => {
  const { rerender } = render(<MarketingPipelineStrip {...base} />);
  expect(screen.getByText("hero.eyebrow")).toBeInTheDocument();

  rerender(<MarketingPipelineStrip {...base} aiOff />);
  expect(screen.getByText("hero.eyebrowNoAi")).toBeInTheDocument();
  expect(screen.queryByText("hero.eyebrow")).not.toBeInTheDocument();
});
