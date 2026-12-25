"use client";

import React from "react";
import { Button } from "@nextui-org/react";
import { BellRing, Volume2, VolumeX } from "lucide-react";
import { getTranslation, useSimpleLocale } from "@/i18n/SimpleTranslationProvider";
import { useOptionalOperationalAlerts } from "./useOperationalAlerts";

interface EnableAlertSoundButtonProps {
  compact?: boolean;
  className?: string;
}

export default function EnableAlertSoundButton({
  compact = false,
  className = "",
}: EnableAlertSoundButtonProps) {
  const { locale } = useSimpleLocale();
  const alerts = useOptionalOperationalAlerts();
  const [busy, setBusy] = React.useState(false);

  // With every alert turned off there is nothing to ring for.
  if (!alerts || alerts.settings?.enabled === false) {
    return null;
  }

  const venueSoundOff = alerts.settings?.sound_enabled === false;
  const off = alerts.audioBlocked || (venueSoundOff && !alerts.deviceSoundOn);
  const label = String(
    getTranslation(
      `businessSettings.notifications.${
        off
          ? venueSoundOff
            ? "turnOnDeviceSound"
            : "enableAlertSound"
          : venueSoundOff
            ? "turnOffDeviceSound"
            : "alertSoundReady"
      }`,
      locale,
    ),
  );
  const Icon = off ? VolumeX : compact ? BellRing : Volume2;

  const handlePress = async () => {
    if (!off && venueSoundOff) {
      alerts.disableDeviceSound();
      return;
    }
    setBusy(true);
    try {
      await alerts.enableSound();
    } finally {
      setBusy(false);
    }
  };

  return (
    <Button
      isIconOnly
      size="sm"
      variant={off ? "solid" : "light"}
      color={off ? "warning" : "default"}
      isLoading={busy}
      onPress={handlePress}
      aria-label={label}
      title={label}
      className={`h-11 w-11 min-w-11 ${className}`}
    >
      <Icon className="w-4 h-4" aria-hidden="true" />
    </Button>
  );
}
