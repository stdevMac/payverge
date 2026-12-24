/** @jest-environment jsdom */
import fs from "fs";
import path from "path";
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { Pagination } from "./Pagination";

describe("Pagination", () => {
  it("offers buttons in a navigation landmark, not a list without items", () => {
    const { rerender } = render(<Pagination total={3} page={1} showControls />);
    expect(screen.getByRole("navigation")).toBeInTheDocument();
    expect(screen.getAllByRole("button").length).toBeGreaterThanOrEqual(3);
    expect(screen.queryByRole("list")).toBeNull();

    rerender(<Pagination total={8} page={4} showControls />);
    expect(screen.queryByRole("list")).toBeNull();
  });

  it("still changes the page", () => {
    const onChange = jest.fn();
    render(
      <Pagination total={3} page={1} onChange={onChange} disableAnimation />,
    );
    fireEvent.click(screen.getByRole("button", { name: /pagination item 2/ }));
    expect(onChange).toHaveBeenCalledWith(2);
  });

  it("is the only importer of the NextUI one", () => {
    const src = path.join(__dirname, "..", "..");
    const offenders = (fs.readdirSync(src, { recursive: true }) as string[])
      .filter((f) => /\.tsx$/.test(f) && !/\.test\.tsx$/.test(f))
      .filter((f) => f !== path.join("components", "ui", "Pagination.tsx"))
      .filter((f) =>
        /import\s*\{[^}]*\bPagination\b[^}]*\}\s*from\s*"@nextui-org\/react"/.test(
          fs.readFileSync(path.join(src, f), "utf8"),
        ),
      );
    expect(offenders).toEqual([]);
  });
});
