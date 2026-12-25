/**
 * @jest-environment jsdom
 */
import { render, screen } from "@testing-library/react";

import { SystemHealthPanel } from "./SystemHealthPanel";
import { getAdminSystemHealth } from "@/api/adminSystem";

jest.mock("@/api/adminSystem", () => ({ getAdminSystemHealth: jest.fn() }));
jest.mock("@/components/admin/primitives", () => ({
  useAdminPolling: jest.fn(),
}));

const health = {
  status: "healthy",
  uptime: "3h",
  version: "1.2.0",
  timestamp: "2026-12-24T00:00:00Z",
  checks: [],
  workers: [],
  queues: [],
};

describe("SystemHealthPanel", () => {
  it("shows the running version with a link to the releases", async () => {
    (getAdminSystemHealth as jest.Mock).mockResolvedValue(health);
    render(<SystemHealthPanel />);

    const link = await screen.findByRole("link", { name: "Version 1.2.0" });
    expect(link).toHaveAttribute(
      "href",
      "https://github.com/stdevMac/payverge/releases",
    );
    expect(screen.getByText("Uptime 3h")).toBeInTheDocument();
  });

  it("shows no version when the server does not report one", async () => {
    (getAdminSystemHealth as jest.Mock).mockResolvedValue({
      ...health,
      version: "",
    });
    render(<SystemHealthPanel />);

    expect(await screen.findByText("Uptime 3h")).toBeInTheDocument();
    expect(screen.queryByText(/^Version/)).not.toBeInTheDocument();
  });
});
