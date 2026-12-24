export interface PrintableStatement {
  lang: string;
  venueName: string;
  title: string;
  period: string;
  /** First column is the line label, the rest are amounts. */
  headers: string[];
  rows: Array<{ cells: string[]; kind?: "detail" | "total" }>;
}

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

/** Standalone page holding only the statement, for useIframePrint. */
export function buildStatementHtml(statement: PrintableStatement): string {
  const { lang, venueName, title, period, headers, rows } = statement;
  const head = headers.map((h) => `<th>${escapeHtml(h)}</th>`).join("");
  const body = rows
    .map(
      ({ cells, kind }) =>
        `<tr${kind ? ` class="${kind}"` : ""}>${headers
          .map((_, i) => `<td>${escapeHtml(cells[i] ?? "")}</td>`)
          .join("")}</tr>`,
    )
    .join("");
  return `<!doctype html><html lang="${escapeHtml(lang)}"><head><meta charset="utf-8"/><title>${escapeHtml(title)}</title>
<style>
  body { font-family: system-ui, sans-serif; color: #1c1917; margin: 0; padding: 24px; }
  h1 { font-size: 20px; margin: 0 0 4px; }
  p { font-size: 13px; margin: 0 0 4px; }
  table { width: 100%; border-collapse: collapse; font-size: 13px; margin-top: 16px; }
  th, td { border-bottom: 1px solid #e7e5e4; padding: 6px 8px; text-align: right; }
  th:first-child, td:first-child { text-align: left; }
  tr { break-inside: avoid; }
  .detail td:first-child { padding-left: 24px; }
  .total td { font-weight: 600; border-top: 2px solid #1c1917; }
</style></head><body>
${venueName ? `<p>${escapeHtml(venueName)}</p>\n` : ""}<h1>${escapeHtml(title)}</h1>
<p>${escapeHtml(period)}</p>
<table><thead><tr>${head}</tr></thead><tbody>${body}</tbody></table>
</body></html>`;
}
