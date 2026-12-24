import { normalizeDocumentLink } from "./documentLink";

describe("normalizeDocumentLink", () => {
  it.each([
    ["example.com/handbook", "https://example.com/handbook"],
    ["example.com:8080/x", "https://example.com:8080/x"],
    [" http://example.com/a?b=c ", "http://example.com/a?b=c"],
    ["", ""],
  ])("%s becomes %s", (typed, link) => {
    expect(normalizeDocumentLink(typed)).toBe(link);
  });

  it.each([
    "javascript:alert(1)",
    "javascript://example.com/%0aalert(1)",
    "data:text/html,hi",
    "mailto:a@example.com",
    "ftp://example.com/x",
    "https://",
    "/files/x.pdf",
    "see the office",
  ])("%s is not a web link", (typed) => {
    expect(normalizeDocumentLink(typed)).toBeNull();
  });
});
