// Issue #795: the owner Overview greeted every venue with "Your business is
// ready to accept payments", even with every payment plugin disabled. The claim
// needs positive evidence: the plugin flags have loaded AND at least one rail is
// enabled. Cash always works, so a venue without a rail is told what it can do
// today, never that it cannot take payments. While the flags are unknown the
// header says nothing about payments.

const STAFF_SUBTITLE_KEYS: Record<string, string> = {
  kitchen: "roleSpecific.kitchen.welcome.subtitle",
  host: "roleSpecific.host.welcome.subtitle",
  server: "roleSpecific.server.welcome.subtitle",
  manager: "roleSpecific.manager.welcome.subtitle",
};

export interface WelcomeSubtitleFlags {
  isStaffUser: boolean;
  staffRole?: string;
  /** The setup guide is on screen and speaks about payments itself. */
  guideVisible?: boolean;
  /** True once the plugin flags actually arrived from the backend. */
  paymentRailsKnown: boolean;
  /** True when at least one payment rail (card or crypto) is enabled. */
  anyPaymentRailEnabled: boolean;
  /** This server has a card provider the venue could connect. */
  cardsOffered?: boolean;
}

/** Null means: no subtitle. */
export function welcomeSubtitleKey({
  isStaffUser,
  staffRole,
  guideVisible = false,
  paymentRailsKnown,
  anyPaymentRailEnabled,
  cardsOffered = false,
}: WelcomeSubtitleFlags): string | null {
  if (isStaffUser) {
    return STAFF_SUBTITLE_KEYS[staffRole ?? ""] ?? "welcome.subtitle";
  }
  if (guideVisible || !paymentRailsKnown) return null;
  if (anyPaymentRailEnabled) return "welcome.subtitle";
  return cardsOffered
    ? "welcome.subtitleNoPaymentRail"
    : "welcome.subtitleCashOnly";
}
