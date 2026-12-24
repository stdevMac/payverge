import type { ReceiptsPage } from "@/api/fiscal";

/** Everything a filtered page says needs attention: receipts and failed jobs. */
export function attentionTotal(page?: ReceiptsPage): number {
  return (page?.total ?? 0) + (page?.failed_jobs_total ?? 0);
}
