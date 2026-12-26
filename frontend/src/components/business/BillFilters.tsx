import React, { useState } from "react";
import {
  Input,
  Select,
  SelectItem,
  Button,
  DatePicker,
} from "@nextui-org/react";
import { parseDate } from "@internationalized/date";
import { Search, RotateCcw } from "lucide-react";
import { shiftDateKey } from "@/utils/businessTime";

/** "refunded" is a paid, closed or voided bill with a refunded payment. */
export type BillHistoryStatus =
  | "all"
  | "paid"
  | "closed"
  | "voided"
  | "refunded";

interface BillFiltersProps {
  searchQuery: string;
  onSearchChange: (value: string) => void;
  dateFrom: string;
  onDateFromChange: (value: string) => void;
  dateTo: string;
  onDateToChange: (value: string) => void;
  statusFilter?: BillHistoryStatus;
  onStatusFilterChange?: (value: BillHistoryStatus) => void;
  onReset: () => void;
  tString: (key: string) => string;
  showStatusFilter?: boolean;
  /** Hide idle date pickers below `sm` so Active Bills stay on the first screen. */
  collapseIdleDates?: boolean;
  /**
   * The venue's date (YYYY-MM-DD). Phones then get Today, Yesterday and This
   * week as one-tap dates.
   */
  today?: string;
}

/** Whole days up to today; the week starts on Monday. */
function quickDates(today: string): { key: string; from: string; to: string }[] {
  const yesterday = shiftDateKey(today, -1);
  const [year, month, day] = today.split("-").map(Number);
  const sinceMonday = (new Date(year, month - 1, day).getDay() + 6) % 7;
  return [
    { key: "today", from: today, to: today },
    { key: "yesterday", from: yesterday, to: yesterday },
    { key: "thisWeek", from: shiftDateKey(today, -sinceMonday), to: today },
  ];
}

export const BillFilters: React.FC<BillFiltersProps> = ({
  searchQuery,
  onSearchChange,
  dateFrom,
  onDateFromChange,
  dateTo,
  onDateToChange,
  statusFilter,
  onStatusFilterChange,
  onReset,
  tString,
  showStatusFilter = false,
  collapseIdleDates = false,
  today,
}) => {
  const searchHint = tString(
    showStatusFilter
      ? "search.billHistoryPlaceholder"
      : "search.activeBillsPlaceholder",
  );
  const quick = today ? quickDates(today) : [];
  // On a Monday "today" and "this week" are the same dates: the first one shows.
  const activeQuick = quick.find(
    ({ from, to }) => from === dateFrom && to === dateTo,
  )?.key;
  const datesAreIdle = (!dateFrom && !dateTo) || Boolean(activeQuick);
  const [datesExpanded, setDatesExpanded] = useState(false);
  const hideIdleDatesOnMobile =
    collapseIdleDates && datesAreIdle && !datesExpanded;
  return (
    <div className="mb-6 rounded-2xl border border-warm-200/80 bg-warm-50/80 p-4 shadow-[0_18px_42px_rgba(46,42,37,0.05)]">
      {/* The other fields go to the next line before the search gets too narrow
          for its hint, in any language and text size. */}
      <div className="flex flex-col gap-4 lg:flex-row lg:flex-wrap lg:items-center">
        {/* Search Input */}
        <div className="min-w-0 lg:min-w-[22rem] lg:flex-1">
          <Input
            value={searchQuery}
            onValueChange={onSearchChange}
            aria-label={searchHint}
            placeholder={searchHint}
            startContent={<Search className="h-4 w-4 text-ink-400" />}
            size="sm"
            className="w-full"
            classNames={{
              input: "text-sm",
              inputWrapper:
                "border border-warm-200/90 bg-white shadow-sm hover:border-brand/35 data-[focus=true]:border-brand data-[focus=true]:ring-2 data-[focus=true]:ring-brand/15",
            }}
          />
        </div>

        {/* Status Filter (for history tab) */}
        {showStatusFilter && statusFilter && onStatusFilterChange && (
          <div
            className="w-full shrink-0 lg:w-52"
            data-testid="bill-history-status-filter"
          >
            <Select
              selectedKeys={[statusFilter]}
              onChange={(e) =>
                e.target.value &&
                onStatusFilterChange(e.target.value as BillHistoryStatus)
              }
              size="sm"
              aria-label={tString("filters.filterByStatusAria")}
              // Single collection array (not static SelectItem siblings) so
              // NextUI's typed items never trip TS2322 when the option set grows.
              items={[
                { key: "all", label: tString("allStatuses") },
                { key: "paid", label: tString("paid") },
                { key: "closed", label: tString("closed") },
                // Voided bills are real money reversals — keep them reachable
                // from the history filter (they were previously invisible in
                // every list). StatusChip already renders them in danger tone.
                { key: "voided", label: tString("voided") },
                { key: "refunded", label: tString("refunded") },
              ]}
              classNames={{
                trigger:
                  "border border-warm-200/90 bg-white shadow-sm hover:border-brand/35 data-[open=true]:border-brand min-w-[11rem]",
                value: "text-sm truncate",
              }}
            >
              {(item) => <SelectItem key={item.key}>{item.label}</SelectItem>}
            </Select>
          </div>
        )}

        {hideIdleDatesOnMobile || quick.length > 0 ? (
          <div className="flex flex-wrap items-center gap-2 sm:hidden">
            {quick.map(({ key, from, to }) => {
              const isOn = key === activeQuick;
              return (
                <button
                  key={key}
                  type="button"
                  aria-pressed={isOn}
                  onClick={() => {
                    onDateFromChange(isOn ? "" : from);
                    onDateToChange(isOn ? "" : to);
                  }}
                  className={`min-h-11 rounded-full border px-4 text-sm font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand ${
                    isOn
                      ? "border-brand bg-brand text-white"
                      : "border-warm-200 bg-white text-ink-700"
                  }`}
                >
                  {tString(`filters.${key}`)}
                </button>
              );
            })}
            {hideIdleDatesOnMobile ? (
              <button
                type="button"
                className="min-h-11 rounded-full px-3 py-1.5 text-sm font-medium text-ink-600"
                onClick={() => setDatesExpanded(true)}
                data-testid="bill-filters-dates-toggle"
              >
                {tString("filters.dateRange")}
              </button>
            ) : null}
          </div>
        ) : null}

        {/* Date Range */}
        <div
          data-testid="bill-filters-dates"
          className={
            hideIdleDatesOnMobile
              ? "hidden flex-col gap-3 sm:flex sm:flex-row sm:items-center"
              : "flex flex-col gap-3 sm:flex-row sm:items-center"
          }
        >
          <DatePicker
            aria-label={tString("filters.fromDateAria")}
            label={tString("filters.fromDate")}
            value={dateFrom ? parseDate(dateFrom) : null}
            maxValue={dateTo ? parseDate(dateTo) : undefined}
            onChange={(value) => onDateFromChange(value?.toString() ?? "")}
            granularity="day"
            size="sm"
            className="w-full sm:w-44"
          />
          <span className="px-2 text-sm font-medium text-ink-500">
            {tString("filters.to")}
          </span>
          <DatePicker
            aria-label={tString("filters.toDateAria")}
            label={tString("filters.toDate")}
            value={dateTo ? parseDate(dateTo) : null}
            minValue={dateFrom ? parseDate(dateFrom) : undefined}
            onChange={(value) => onDateToChange(value?.toString() ?? "")}
            granularity="day"
            size="sm"
            className="w-full sm:w-44"
          />
        </div>

        {/* Reset Button */}
        <Button
          variant="light"
          size="sm"
          onPress={onReset}
          radius="full"
          startContent={<RotateCcw className="h-4 w-4" />}
          className="font-medium text-ink-600 hover:bg-white hover:text-ink-900"
        >
          {tString("reset")}
        </Button>
      </div>
    </div>
  );
};
