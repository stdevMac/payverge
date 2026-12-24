/** @jest-environment jsdom */
import { act, renderHook, waitFor } from "@testing-library/react";

import { inventoryApi } from "@/api/inventory";
import {
  useInventoryMovements,
  useItemMovementHistory,
} from "./useInventoryMovements";

jest.mock("@/api/inventory", () => ({
  inventoryApi: {
    listMovementsPage: jest.fn(),
  },
}));

const mockPage = inventoryApi.listMovementsPage as jest.Mock;

describe("useInventoryMovements", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockPage.mockResolvedValue({ movements: [], total: 0, offset: 0, limit: 25 });
  });

  it("does not fetch while disabled", () => {
    renderHook(() =>
      useInventoryMovements({
        businessId: 7,
        itemFilter: "",
        typeFilter: "",
        enabled: false,
      }),
    );
    expect(mockPage).not.toHaveBeenCalled();
  });

  it("fetches server-side with item + type filters and offset paging", async () => {
    mockPage.mockResolvedValue({
      movements: [{ id: 1 }],
      total: 40,
      offset: 0,
      limit: 25,
    });

    const { result } = renderHook(() =>
      useInventoryMovements({
        businessId: 7,
        itemFilter: "3",
        typeFilter: "waste",
        enabled: true,
      }),
    );

    await waitFor(() => expect(result.current.total).toBe(40));
    expect(mockPage).toHaveBeenCalledWith(7, {
      itemId: 3,
      movementType: "waste",
      limit: 25,
      offset: 0,
    });
    // 40 rows / 25 per page = 2 pages.
    expect(result.current.totalPages).toBe(2);
  });

  it("requests the correct offset when paging forward", async () => {
    mockPage.mockResolvedValue({
      movements: [],
      total: 40,
      offset: 25,
      limit: 25,
    });
    const { result } = renderHook(() =>
      useInventoryMovements({
        businessId: 7,
        itemFilter: "",
        typeFilter: "",
        enabled: true,
      }),
    );
    await waitFor(() => expect(mockPage).toHaveBeenCalled());

    act(() => result.current.setPage(2));

    await waitFor(() =>
      expect(mockPage).toHaveBeenLastCalledWith(7, {
        itemId: undefined,
        movementType: undefined,
        limit: 25,
        offset: 25,
      }),
    );
  });

  it("surfaces fetch errors instead of swallowing them", async () => {
    mockPage.mockRejectedValue(new Error("boom"));
    const { result } = renderHook(() =>
      useInventoryMovements({
        businessId: 7,
        itemFilter: "",
        typeFilter: "",
        enabled: true,
      }),
    );
    await waitFor(() => expect(result.current.error).toBe("boom"));
  });
});

describe("useItemMovementHistory", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockPage.mockResolvedValue({ movements: [], total: 0, offset: 0, limit: 10 });
  });

  it("does not fetch until an item is selected", () => {
    renderHook(() => useItemMovementHistory(7, null));
    expect(mockPage).not.toHaveBeenCalled();
  });

  it("fetches the first page scoped to the item and reports hasMore", async () => {
    mockPage.mockResolvedValue({
      movements: Array.from({ length: 10 }, (_, i) => ({ id: i })),
      total: 25,
      offset: 0,
      limit: 10,
    });
    const { result } = renderHook(() => useItemMovementHistory(7, 3));
    await waitFor(() => expect(result.current.movements).toHaveLength(10));
    expect(mockPage).toHaveBeenCalledWith(7, {
      itemId: 3,
      limit: 10,
      offset: 0,
    });
    expect(result.current.hasMore).toBe(true);
    expect(result.current.total).toBe(25);
  });

  it("pages through more than 200 movements and drops repeated rows", async () => {
    let recorded = 230;
    mockPage.mockImplementation((_id, { limit, offset }) =>
      Promise.resolve({
        // Newest first, so the ids count down.
        movements: Array.from({ length: recorded }, (_, i) => ({
          id: recorded - i,
        })).slice(offset, offset + limit),
        total: recorded,
        offset,
        limit,
      }),
    );
    const { result } = renderHook(() => useItemMovementHistory(7, 3));
    await waitFor(() => expect(result.current.movements).toHaveLength(10));
    recorded = 231;
    for (let page = 0; page < 30 && result.current.hasMore; page++) {
      await act(async () => result.current.loadMore());
    }
    expect(result.current.hasMore).toBe(false);
    const ids = result.current.movements.map(({ id }) => id);
    expect(ids).toHaveLength(230);
    expect(new Set(ids).size).toBe(230);
    expect(ids).toContain(1);

    // Reloading shows the new one without folding the list.
    await act(async () => result.current.reload());
    expect(result.current.movements[0].id).toBe(231);
    expect(result.current.movements).toHaveLength(200);
    expect(result.current.hasMore).toBe(true);
  });

  it("starts over when another item is opened", async () => {
    mockPage.mockImplementation((_id, { itemId, limit, offset }) =>
      Promise.resolve({
        movements: [{ id: itemId * 100 + offset }],
        total: 5,
        offset,
        limit,
      }),
    );
    const { result, rerender } = renderHook(
      ({ item }) => useItemMovementHistory(7, item),
      { initialProps: { item: 3 } },
    );
    await waitFor(() => expect(result.current.movements).toHaveLength(1));
    await act(async () => result.current.loadMore());
    rerender({ item: 4 });
    await waitFor(() =>
      expect(result.current.movements).toEqual([{ id: 400 }]),
    );
  });
});
