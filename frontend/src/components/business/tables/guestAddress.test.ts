import {
  guestTableUrl,
  readableSiteAddress,
  unreachableHost,
} from "./guestAddress";

jest.mock("@/config/publicConfig", () => ({
  getSiteUrl: () => "https://venue.example",
}));

describe("guest table address", () => {
  it("uses the public address of the venue", () => {
    expect(guestTableUrl("ABC")).toBe("https://venue.example/t/ABC");
    expect(readableSiteAddress()).toBe("venue.example");
    expect(readableSiteAddress("http://10.0.0.5:8080")).toBe("10.0.0.5:8080");
  });

  it.each([
    "http://localhost:3000",
    "http://127.0.0.1",
    "http://10.1.2.3",
    "http://172.16.0.9",
    "http://172.31.0.9",
    "http://192.168.1.20:8080",
    "http://169.254.1.1",
    "http://[::1]:3000",
    "http://[fd12:3456::1]",
    "http://[fe80::1]",
    "http://payverge",
    "http://macbook.local",
    "http://pos.lan",
  ])("knows that phones cannot open %s", (url) => {
    expect(unreachableHost(url)).toBe(new URL(url).hostname);
  });

  it.each([
    "https://venue.example",
    "https://10.example.com",
    "https://local.example.com",
    "http://172.32.0.1",
    "http://8.8.8.8",
    "http://[2606:4700::1]",
    "not a url",
  ])("does not warn about %s", (url) => {
    expect(unreachableHost(url)).toBeNull();
  });
});
