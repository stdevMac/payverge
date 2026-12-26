import { changedLinks, saveListChanges, savedList } from "./listChanges";

interface Photo {
  id: number;
  url: string;
  caption: string;
}
const photo = (id: number, url: string, caption = ""): Photo => ({ id, url, caption });
const fields = ({ url, caption }: Photo) => ({ url, caption });

function setup(stored: Photo[]) {
  const saved = savedList(stored, fields);
  const save = jest.fn();
  const load = jest.fn();
  return {
    save,
    load,
    run: (rows: Photo[]) =>
      saveListChanges(rows, saved, {
        fields,
        load,
        isSame: (a, b) => a.url === b.url,
        save,
      }),
  };
}

describe("saveListChanges", () => {
  it("sends changed, new and removed rows only, new ones without the local id", async () => {
    const { save, run } = setup([photo(1, "a"), photo(2, "b"), photo(3, "c")]);
    save.mockResolvedValueOnce({ ids: [2, 9] }).mockResolvedValue({ ids: [9] });
    const rows = [photo(1, "a"), photo(2, "b", "Terrace"), photo(-1, "d")];
    await run(rows);
    expect(save).toHaveBeenLastCalledWith(
      [
        { id: 2, url: "b", caption: "Terrace" },
        { id: undefined, url: "d", caption: "" },
      ],
      [3],
    );

    await run(rows);
    expect(save).toHaveBeenCalledTimes(1);

    // The new row is known by its server id from now on.
    await run([photo(1, "a"), photo(2, "b", "Terrace"), photo(-1, "d", "Bar")]);
    expect(save).toHaveBeenLastCalledWith([{ id: 9, url: "d", caption: "Bar" }], []);
    await run([photo(1, "a")]);
    expect(save).toHaveBeenLastCalledWith([], [2, 9]);
  });

  it("after a failed save, takes over new rows that did arrive", async () => {
    const { save, load, run } = setup([photo(1, "a")]);
    save.mockRejectedValueOnce(new Error("timeout"));
    await expect(run([photo(1, "a"), photo(-1, "b")])).rejects.toThrow("timeout");
    load.mockResolvedValue([photo(1, "a"), photo(5, "elsewhere"), photo(6, "b")]);
    save.mockResolvedValue({ ids: [6] });
    await run([photo(1, "a"), photo(-1, "b")]);
    expect(save).toHaveBeenLastCalledWith([{ id: 6, url: "b", caption: "" }], []);
  });

  it("after a failed save, removes a new row that arrived and was deleted here", async () => {
    const { save, load, run } = setup([]);
    save.mockRejectedValueOnce(new Error("timeout"));
    await expect(run([photo(-1, "b"), photo(-2, "c")])).rejects.toThrow("timeout");
    load.mockResolvedValue([photo(6, "b")]);
    save.mockResolvedValue({ ids: [] });
    await run([]);
    expect(save).toHaveBeenLastCalledWith([], [6]);
  });

  it("sends an edit again after a failed save, even if put back", async () => {
    const { save, load, run } = setup([photo(1, "a")]);
    save.mockRejectedValueOnce(new Error("timeout"));
    await expect(run([photo(1, "a", "x")])).rejects.toThrow("timeout");
    save.mockResolvedValue({ ids: [1] });
    await run([photo(1, "a")]);
    expect(save).toHaveBeenLastCalledWith([{ id: 1, url: "a", caption: "" }], []);
    expect(load).not.toHaveBeenCalled();
  });
});

describe("changedLinks", () => {
  it("sends nothing for a link that was typed and emptied", () => {
    expect(changedLinks({ instagram: "", facebook: "us" }, { facebook: "us" })).toEqual({});
  });
  it("sends changed and cleared links, and those of a failed save", () => {
    expect(
      changedLinks(
        { instagram: "new", facebook: "", tiktok: "" },
        { instagram: "old", facebook: "us", tiktok: null },
      ),
    ).toEqual({ instagram: "new", facebook: "", tiktok: "" });
  });
});
