import { lazy, Suspense } from "react";
import type { AssistantAnalyticsContext } from "./assistantAnalytics";
import { stripSimpleMarkdown } from "@/utils/stripSimpleMarkdown";

export interface AssistantRichTextProps {
  content: string;
  format?: "markdown" | "plain_text";
  className?: string;
  analytics?: AssistantAnalyticsContext;
}

function PlainAnswer({ content }: { content: string }) {
  return (
    <div className="whitespace-pre-wrap">{stripSimpleMarkdown(content)}</div>
  );
}

// Safari before 16.4 cannot run the markdown code (see AssistantMarkdown). It
// shows the answer as plain text instead.
const AssistantMarkdown = lazy<
  (props: Pick<AssistantRichTextProps, "content" | "analytics">) => React.ReactNode
>(() =>
  import("./AssistantMarkdown").catch(() => ({ default: PlainAnswer })),
);

export function AssistantRichText({
  content,
  format = "markdown",
  className,
  analytics,
}: AssistantRichTextProps) {
  const rootClassName = ["text-body-md text-ink-800", className]
    .filter(Boolean)
    .join(" ");

  // plain_text: keep whitespace, but strip lightweight markdown markers so
  // **bold**/lists never leak as raw asterisks when a producer mis-tags format.
  if (format === "plain_text") {
    return (
      <div className={`${rootClassName} whitespace-pre-wrap`}>
        {stripSimpleMarkdown(content)}
      </div>
    );
  }

  return (
    <div className={rootClassName}>
      <Suspense fallback={<PlainAnswer content={content} />}>
        <AssistantMarkdown content={content} analytics={analytics} />
      </Suspense>
    </div>
  );
}
