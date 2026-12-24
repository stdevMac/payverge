"use client";

import React from "react";
import {
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  ModalFooter,
  Button,
  Input,
} from "@nextui-org/react";
import { Copy, KeyRound, MailWarning } from "lucide-react";
import { toast } from "react-hot-toast";

interface InviteLinkFallbackModalProps {
  isOpen: boolean;
  /** Which message group to show: the invite link, or a member's sign-in link. */
  copyKey?: "inviteFallback" | "signInLink";
  minutes?: number;
  email: string;
  invitationUrl: string;
  onClose: () => void;
  tString: (key: string) => string;
}

// P2-21: shown when the backend created the invitation but reported
// email_sent:false (provider outage / email unconfigured). The inviter is
// already authorized to mint invitations, so showing them the tokenized link
// grants no new privilege — it just makes delivery possible out-of-band.
export default function InviteLinkFallbackModal({
  isOpen,
  copyKey = "inviteFallback",
  minutes,
  email,
  invitationUrl,
  onClose,
  tString,
}: InviteLinkFallbackModalProps) {
  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(invitationUrl);
      toast.success(tString(`${copyKey}.copied`));
    } catch {
      toast.error(tString(`${copyKey}.copyFailed`));
    }
  };

  return (
    <Modal isOpen={isOpen} onClose={onClose} size="lg">
      <ModalContent>
        <ModalHeader className="flex items-center gap-2">
          {copyKey === "signInLink" ? (
            <KeyRound className="w-5 h-5 text-brand" />
          ) : (
            <MailWarning className="w-5 h-5 text-amber-600" />
          )}
          {tString(`${copyKey}.title`)}
        </ModalHeader>
        <ModalBody>
          <p className="text-sm text-ink-600">
            {tString(`${copyKey}.description`)
              .replace("{email}", email)
              .replace("{minutes}", String(minutes ?? ""))}
          </p>
          <Input
            isReadOnly
            value={invitationUrl}
            variant="bordered"
            aria-label={tString(`${copyKey}.linkLabel`)}
            endContent={
              <Button
                isIconOnly
                size="sm"
                variant="light"
                aria-label={tString(`${copyKey}.copy`)}
                onPress={handleCopy}
              >
                <Copy className="w-4 h-4" />
              </Button>
            }
          />
        </ModalBody>
        <ModalFooter>
          <Button color="primary" onPress={onClose}>
            {tString(`${copyKey}.done`)}
          </Button>
        </ModalFooter>
      </ModalContent>
    </Modal>
  );
}
