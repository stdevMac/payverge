"use client";

import React from "react";
import {
  ArrowRight,
  ClipboardList,
  FileText,
  PenLine,
  Sparkles,
  type LucideIcon,
} from "lucide-react";
import { useInstance } from "@/hooks/useInstance";

export interface MenuFrontDoorProps {
  tString: (key: string) => string;
  onAddCategoryOpen: () => void;
  onOpenAIFeature?: (feature: "pdf" | "wizard" | "paste") => void;
  /** The manual path creates categories (menu:categories). */
  canAddCategory?: boolean;
  /** Scanning, describing and pasting import a menu (menu:write). */
  canImport?: boolean;
}

interface FrontDoorTile {
  key: "scan" | "describe" | "paste" | "manual";
  title: string;
  description: string;
  badge?: string;
  icon: LucideIcon;
  onPress: () => void;
}

/**
 * The ways into an empty menu: scan the printed one, describe the place to AI,
 * paste a list, or build it by hand. The first two need an LLM provider on
 * this server; without one, a line says who can turn it on.
 */
export default function MenuFrontDoor({
  tString,
  onAddCategoryOpen,
  onOpenAIFeature,
  canAddCategory = true,
  canImport = true,
}: MenuFrontDoorProps) {
  const aiOff = useInstance().isOff("ai");
  const allTiles: FrontDoorTile[] = [
    {
      key: "scan",
      title: tString("ai.emptyState.pdf.title"),
      description: tString("ai.emptyState.pdf.description"),
      badge: tString("ai.emptyState.badges.ai"),
      icon: FileText,
      onPress: () => {
        onOpenAIFeature?.("pdf");
      },
    },
    {
      key: "describe",
      title: tString("ai.emptyState.wizard.title"),
      description: tString("ai.emptyState.wizard.description"),
      badge: tString("ai.emptyState.badges.ai"),
      icon: Sparkles,
      onPress: () => {
        onOpenAIFeature?.("wizard");
      },
    },
    {
      key: "paste",
      title: tString("ai.emptyState.paste.title"),
      description: tString("ai.emptyState.paste.description"),
      icon: ClipboardList,
      onPress: () => {
        onOpenAIFeature?.("paste");
      },
    },
    {
      key: "manual",
      title: tString("ai.emptyState.manual.title"),
      description: tString("ai.emptyState.manual.description"),
      badge: tString("ai.emptyState.badges.manual"),
      icon: PenLine,
      onPress: onAddCategoryOpen,
    },
  ];
  const tiles = allTiles.filter(({ key }) => {
    if (key === "manual") return canAddCategory;
    return canImport && (key === "paste" || !aiOff);
  });
  if (tiles.length === 0) return null;

  return (
    <div className={`mx-auto w-full ${tiles.length === 1 ? "max-w-sm" : "max-w-2xl"}`}>
      <div className={`grid gap-3 ${tiles.length === 1 ? "" : "md:grid-cols-2"}`}>
        {tiles.map(({ key, title, description, badge, icon: Icon, onPress }) => (
          <button
            key={key}
            type="button"
            onClick={onPress}
            className="group flex items-start gap-3 rounded-2xl border border-warm-200/90 bg-white p-4 text-left shadow-sm transition-colors hover:border-brand/30 hover:bg-warm-50/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand"
          >
            <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-2xl bg-brand text-white shadow-sm">
              <Icon className="h-5 w-5" aria-hidden="true" />
            </span>
            <span className="min-w-0 flex-1">
              <h4 className="font-semibold text-ink-900">{title}</h4>
              <span className="mt-1 block text-sm leading-5 text-ink-600">
                {description}
              </span>
              {badge ? (
                <span className="mt-2 inline-flex rounded-full bg-brand-50 px-2 py-0.5 text-xs font-medium text-brand-700">
                  {badge}
                </span>
              ) : null}
            </span>
            <ArrowRight
              className="mt-3 h-4 w-4 shrink-0 text-ink-400 transition-colors group-hover:text-brand"
              aria-hidden="true"
            />
          </button>
        ))}
      </div>
      {aiOff && canImport ? (
        <p className="mt-4 text-sm text-ink-500">{tString("ai.emptyState.off")}</p>
      ) : null}
    </div>
  );
}
