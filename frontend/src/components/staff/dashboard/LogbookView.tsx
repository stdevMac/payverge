"use client";

import React, { useState } from "react";
import { Button, Chip, SelectItem, Textarea } from "@nextui-org/react";
import { LabelledSelect } from "@/components/ui/LabelledSelect";
import { ClipboardList } from "lucide-react";
import { EmptyState } from "@/components/ui/EmptyState";
import { SkeletonList } from "@/components/ui/skeletons";
import type { ShiftNote, ShiftNoteCategory } from "@/api/logbook";
import { latestShiftNoteDays } from "@/utils/shiftNotes";

// Presentational logbook surface (Slice 8). Labels-prop contract: every string
// comes from `labels` — no inline copy. House style: rounded-xl/border cards,
// font-title heading, teal accent, shared EmptyState, role="status" loading.
// NO money here — handover notes never carry dollars.

const CATEGORY_ORDER: ShiftNoteCategory[] = ["sales", "guests", "staffing", "maintenance", "other"];

export interface LogbookLabels {
  title: string;
  subtitle: string;
  composeLabel: string;
  categoryLabel: string;
  contentLabel: string;
  contentPlaceholder: string;
  submit: string;
  emptyTitle: string;
  emptySubtitle: string;
  loading: string;
  categories: Record<ShiftNoteCategory, string>; // localized category labels
}

export interface LogbookViewProps {
  notes: ShiftNote[];
  labels: LogbookLabels;
  /** Heading for a YYYY-MM-DD filing day. */
  formatDay: (day: string) => string;
  formatTime: (iso: string) => string;
  loading?: boolean;
  submitting?: boolean;
  /** Replaces the feed when it could not be loaded; composing stays available. */
  loadError?: React.ReactNode;
  /** Rejects when the note was not saved, so the text is kept. */
  onSubmit: (input: {
    category: ShiftNoteCategory;
    content: string;
  }) => Promise<unknown>;
}

export default function LogbookView({
  notes,
  labels,
  formatDay,
  formatTime,
  loading,
  submitting,
  loadError,
  onSubmit,
}: LogbookViewProps) {
  const [category, setCategory] = useState<ShiftNoteCategory>("sales");
  const [content, setContent] = useState("");

  const handleSubmit = async () => {
    const trimmed = content.trim();
    if (!trimmed || submitting) return;
    try {
      await onSubmit({ category, content: trimmed });
    } catch {
      return; // The container reports it; the note stays in the box.
    }
    setContent("");
  };

  return (
    <section aria-label={labels.title} className="space-y-4">
      <header>
        <h2 className="font-title text-base text-gray-900">{labels.title}</h2>
        <p className="text-sm text-gray-500">{labels.subtitle}</p>
      </header>

      {/* Compose */}
      <div className="rounded-xl border border-gray-200 p-4">
        <h3 className="mb-3 text-sm font-medium text-gray-900">{labels.composeLabel}</h3>
        <LabelledSelect
          label={labels.categoryLabel}
          selectedKeys={[category]}
          onChange={(e) =>
              e.target.value && setCategory(e.target.value as ShiftNoteCategory)
            }
          className="mb-3"
        >
          {CATEGORY_ORDER.map((key) => (
            <SelectItem key={key} value={key}>
              {labels.categories[key]}
            </SelectItem>
          ))}
        </LabelledSelect>
        <Textarea
          aria-label={labels.contentLabel}
          label={labels.contentLabel}
          placeholder={labels.contentPlaceholder}
          value={content}
          onValueChange={setContent}
          isReadOnly={submitting}
          minRows={2}
          className="mb-3"
        />
        <Button
          color="primary"
          className="w-full bg-brand-dark"
          onPress={() => void handleSubmit()}
          isDisabled={!content.trim()}
          isLoading={submitting}
        >
          {labels.submit}
        </Button>
      </div>

      {/* Feed */}
      {loading ? (
        <SkeletonList rows={3} ariaLabel={labels.loading} />
      ) : loadError ? (
        loadError
      ) : notes.length === 0 ? (
        <EmptyState icon={ClipboardList} title={labels.emptyTitle} subtitle={labels.emptySubtitle} />
      ) : (
        latestShiftNoteDays(notes).map(({ day, notes: dayNotes }) => (
          <div key={day} className="space-y-2">
            <h3 className="text-sm font-medium text-ink-900">{formatDay(day)}</h3>
            <ul className="space-y-3">
              {dayNotes.map((n) => (
                <li key={n.id} className="rounded-xl border border-gray-200 p-4">
                  <div className="mb-2 flex items-center justify-between">
                    <Chip size="sm" variant="flat" className="bg-brand-50 text-brand">
                      {labels.categories[n.category]}
                    </Chip>
                    <span className="text-xs text-ink-500">{formatTime(n.created_at)}</span>
                  </div>
                  <p className="whitespace-pre-wrap text-sm text-gray-900">{n.content}</p>
                </li>
              ))}
            </ul>
          </div>
        ))
      )}
    </section>
  );
}
