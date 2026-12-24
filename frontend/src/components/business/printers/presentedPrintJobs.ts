/**
 * Print jobs this browser already sent to its printer and that still wait for
 * the operator's answer. A lease can expire while the print dialog is open or
 * the device sleeps, or the tab can reload; the server then hands the same job
 * out again. Remembering it lets the station ask "did it print?" instead of
 * printing a second copy. localStorage, so another tab taking over the station
 * knows as well.
 */
const MAX_REMEMBERED = 50;
const storageKey = (businessId: number) =>
  `payverge_print_presented:${businessId}`;

const read = (businessId: number): number[] => {
  try {
    const parsed: unknown = JSON.parse(
      window.localStorage.getItem(storageKey(businessId)) ?? "[]",
    );
    return Array.isArray(parsed)
      ? parsed.filter((id): id is number => Number.isInteger(id))
      : [];
  } catch {
    return [];
  }
};

const write = (businessId: number, ids: number[]) => {
  try {
    window.localStorage.setItem(
      storageKey(businessId),
      JSON.stringify(ids.slice(-MAX_REMEMBERED)),
    );
  } catch {
    // Storage blocked: the station still works, only without this memory.
  }
};

export const wasPresentedHere = (businessId: number, jobId: number): boolean =>
  read(businessId).includes(jobId);

export const rememberPresented = (businessId: number, jobId: number): void =>
  write(businessId, [...read(businessId).filter((id) => id !== jobId), jobId]);

export const forgetPresented = (businessId: number, jobId: number): void =>
  write(
    businessId,
    read(businessId).filter((id) => id !== jobId),
  );
