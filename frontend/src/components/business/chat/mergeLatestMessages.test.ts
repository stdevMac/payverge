import type { ChatMessage } from "@/api/chat";
import { mergeLatestMessages } from "./mergeLatestMessages";

const list = (...ids: number[]) => ids.map((id) => ({ id }) as ChatMessage);
const ids = (messages: ChatMessage[]) => messages.map((m) => m.id);

describe("mergeLatestMessages", () => {
  it("keeps older messages and takes the page for its own range", () => {
    // 5 was deleted by a moderator, 7 is new.
    expect(
      ids(mergeLatestMessages(list(1, 2, 4, 5, 6), list(4, 6, 7), false)),
    ).toEqual([1, 2, 4, 6, 7]);
  });
  it("starts over when more than a page arrived, instead of hiding a gap", () => {
    expect(ids(mergeLatestMessages(list(1, 2), list(8, 9), false))).toEqual([8, 9]);
  });
  it("trusts a page that holds the whole history", () => {
    expect(ids(mergeLatestMessages(list(1, 2, 3), list(2, 3), true))).toEqual([2, 3]);
  });
});
