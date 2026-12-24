/** @jest-environment node */
jest.mock("@/config/serverConfig", () => ({
  ...jest.requireActual("@/config/serverConfig"),
  isSeoIndexingEnabled: () => true,
}));
jest.mock("@/lib/instance/serverHome", () => ({
  getServerHome: jest.fn().mockResolvedValue(null),
}));
const mockInstance = jest.fn();
jest.mock("@/lib/instance/serverInstance", () => ({
  getServerInstanceInfo: () => mockInstance(),
}));

import sitemap from "../sitemap";

const realFetch = global.fetch;
beforeEach(() => {
  global.fetch = jest.fn().mockResolvedValue({ ok: false }) as never;
});
afterEach(() => {
  global.fetch = realFetch;
});

it.each([
  ["open", true],
  ["invite", false],
  ["closed", false],
  [undefined, true],
])("with registration %s, lists the sign-up page: %s", async (mode, listed) => {
  mockInstance.mockResolvedValue(mode ? { registration_mode: mode } : null);
  const urls = (await sitemap()).map((entry) => entry.url);
  expect(urls.some((url) => url.endsWith("/business/register"))).toBe(listed);
});
