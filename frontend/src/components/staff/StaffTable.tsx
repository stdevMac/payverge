"use client";

import React from "react";
import {
  Button,
  Table,
  TableHeader,
  TableColumn,
  TableBody,
  TableRow,
  TableCell,
} from "@nextui-org/react";
import {
  Users,
  Trash2,
  Edit,
  KeyRound,
  LockKeyhole,
  UserPlus,
} from "lucide-react";
import * as StaffAPI from "../../api/staff";
import IconTile from "@/components/ui/IconTile";
import { EmptyState } from "@/components/ui/EmptyState";
import { tableClassNames } from "../business/shared/tableStyles";
import { sectionHeadingClass } from "@/components/ui/headingStyles";
import { btnPrimaryNextUI, touchIconBtn } from "@/components/ui/buttonStyles";
import { useMediaQuery } from "@/hooks/useMediaQuery";
import { StatusChip, type StatusTone } from "../ui/StatusChip";

type Staff = StaffAPI.StaffMember;

interface StaffTableProps {
  staff: Staff[];
  getRoleLabel: (role: Staff["role"]) => string;
  getRoleDescription: (role: Staff["role"]) => string;
  tString: (key: string) => string;
  formatDate: (dateString: string) => string;
  handleUpdateRole: (staff: Staff) => void;
  handleRemoveStaff: (staffId: number, staffName: string) => void;
  /** Hide the row actions the backend would refuse this viewer. */
  canManage?: (staff: Staff) => boolean;
  canRemove?: (staff: Staff) => boolean;
  /** Sets or resets the member's PIN. Omit when the viewer may not. */
  onSetPin?: (staff: Staff) => void;
  canSetPin?: (staff: Staff) => boolean;
  onInviteClick?: () => void;
  /** Creates a one-time sign-in link. Omit when the viewer may not. */
  onSignInLink?: (staff: Staff) => void;
  canCreateSignInLink?: (staff: Staff) => boolean;
  /** The member whose link is being created. */
  signInLinkLoadingId?: number | null;
  /**
   * L5-15: when a search/filter is active and the list is empty, show the
   * filtered empty framing (not the cold-start "no team yet" setup copy).
   */
  isFiltered?: boolean;
  filterQuery?: string;
  onClearFilter?: () => void;
  /** Optional translated title/body for filtered empty (P-owned keys). */
  filteredEmptyTitle?: string;
  filteredEmptyBody?: string;
}

// Role no longer carries a rainbow of colors: only manager is elevated (info),
// every other role reads as neutral so the table scans calmly.
const roleTones: Record<string, StatusTone> = {
  manager: "info",
};

const roleTone = (role: Staff["role"]): StatusTone =>
  roleTones[role] ?? "neutral";

function staffActionName(template: string, name: string): string {
  return template.includes("{name}")
    ? template.replace("{name}", name)
    : `${template} ${name}`;
}

export default function StaffTable({
  staff,
  getRoleLabel,
  getRoleDescription,
  tString,
  formatDate,
  handleUpdateRole,
  handleRemoveStaff,
  canManage = () => true,
  canRemove = () => true,
  onSetPin,
  canSetPin = () => true,
  onInviteClick,
  onSignInLink,
  canCreateSignInLink = () => true,
  signInLinkLoadingId = null,
  isFiltered = false,
  filterQuery = "",
  onClearFilter,
  filteredEmptyTitle,
  filteredEmptyBody,
}: StaffTableProps) {
  // The table's last column, the buttons, is off a phone's screen.
  const isPhone = useMediaQuery("(max-width: 767px)");
  if (staff.length === 0) {
    if (isFiltered) {
      const title =
        filteredEmptyTitle ||
        tString("table.noStaffFound");
      const subtitle =
        filteredEmptyBody ||
        tString("table.adjustSearch");
      return (
        <div className="mb-6">
          <EmptyState
            panel
            icon={Users}
            title={title}
            subtitle={subtitle}
            action={
              onClearFilter ? (
                <Button
                  radius="full"
                  className={btnPrimaryNextUI}
                  onPress={onClearFilter}
                >
                  {tString("search.clear")}
                </Button>
              ) : undefined
            }
          />
        </div>
      );
    }
    return (
      <div className="mb-6">
        <EmptyState
          panel
          icon={Users}
          title={tString("table.noStaffYet")}
          subtitle={tString("table.inviteFirstStaff")}
          action={
            onInviteClick ? (
              <Button
                radius="full"
                className={btnPrimaryNextUI}
                onPress={onInviteClick}
                startContent={<UserPlus className="w-4 h-4" />}
              >
                {tString("buttons.inviteStaff")}
              </Button>
            ) : undefined
          }
        />
      </div>
    );
  }

  const renderName = (member: Staff) => (
    <div className="flex min-w-0 flex-col gap-0.5">
      <div className="flex items-center gap-2">
        <p className="font-medium text-ink-900">{member.name}</p>
        {member.is_active === false && (
          <StatusChip
            tone="neutral"
            label={tString("table.inactive")}
          />
        )}
        {member.pin_missing ? (
          <span title={tString("table.noPinHint")}>
            <StatusChip tone="warn" label={tString("table.noPin")} />
          </span>
        ) : null}
      </div>
      {member.email ? (
        <p
          className="max-w-[14rem] truncate text-xs text-ink-500"
          title={member.email}
        >
          {member.email}
        </p>
      ) : null}
    </div>
  );

  const renderActions = (member: Staff) => (
    <div className="flex gap-2">
      {canManage(member) && (
        <Button
          isIconOnly
          aria-label={staffActionName(
            tString("table.manageStaffNamed"),
            member.name,
          )}
          size="sm"
          variant="light"
          onPress={() => handleUpdateRole(member)}
          className={`${touchIconBtn} text-ink-600 hover:text-brand`}
          title={staffActionName(
            tString("table.manageStaffNamed"),
            member.name,
          )}
        >
          <Edit className="w-4 h-4" />
        </Button>
      )}
      {onSignInLink &&
        member.is_active !== false &&
        canCreateSignInLink(member) && (
          <Button
            isIconOnly
            aria-label={staffActionName(
              tString("table.signInLinkNamed"),
              member.name,
            )}
            size="sm"
            variant="light"
            isLoading={signInLinkLoadingId === member.id}
            onPress={() => onSignInLink(member)}
            className={`${touchIconBtn} text-ink-600 hover:text-brand`}
            title={staffActionName(
              tString("table.signInLinkNamed"),
              member.name,
            )}
          >
            <KeyRound className="w-4 h-4" />
          </Button>
        )}
      {onSetPin &&
        member.is_active !== false &&
        canSetPin(member) && (
          <Button
            isIconOnly
            aria-label={staffActionName(
              tString("table.setPinNamed"),
              member.name,
            )}
            size="sm"
            variant="light"
            onPress={() => onSetPin(member)}
            className={`${touchIconBtn} text-ink-600 hover:text-brand`}
            title={staffActionName(
              tString("table.setPinNamed"),
              member.name,
            )}
          >
            <LockKeyhole className="w-4 h-4" />
          </Button>
        )}
      {canRemove(member) && (
        <Button
          isIconOnly
          aria-label={staffActionName(
            tString("table.removeStaffNamed"),
            member.name,
          )}
          size="sm"
          variant="light"
          onPress={() =>
            handleRemoveStaff(member.id, member.name)
          }
          className={`${touchIconBtn} text-ink-600 hover:text-red-600`}
          title={staffActionName(
            tString("table.removeStaffNamed"),
            member.name,
          )}
        >
          <Trash2 className="w-4 h-4" />
        </Button>
      )}
    </div>
  );

  return (
    <div className="mb-6 rounded-2xl border border-warm-200 bg-white">
      <div className="border-b border-warm-200 p-4 sm:p-6">
        <div className="flex items-center gap-3">
          <IconTile icon={Users} size="lg" />
          <div>
            <h2 className={sectionHeadingClass}>
              {tString("table.staffTitle")}
            </h2>
            <p className="text-ink-600 font-light text-sm">
              {tString("table.staffSubtitle")}
            </p>
          </div>
        </div>
      </div>
      <div className="p-4 sm:p-6">
        {isPhone ? (
          <ul
            aria-label={tString("table.tableAria")}
            className="divide-y divide-warm-100"
          >
            {staff.map((member) => (
              <li key={member.id} className="space-y-2 py-4 first:pt-0 last:pb-0">
                <div className="flex items-start justify-between gap-3">
                  {renderName(member)}
                  <StatusChip
                    tone={roleTone(member.role)}
                    label={getRoleLabel(member.role)}
                  />
                </div>
                {renderActions(member)}
              </li>
            ))}
          </ul>
        ) : (
        <Table
          aria-label={tString("table.tableAria")}
          removeWrapper
          classNames={tableClassNames}
        >
          <TableHeader>
            <TableColumn>{tString("table.columns.name")}</TableColumn>
            <TableColumn>{tString("table.columns.role")}</TableColumn>
            <TableColumn>{tString("table.columns.joined")}</TableColumn>
            <TableColumn>{tString("table.columns.actions")}</TableColumn>
          </TableHeader>
          <TableBody>
            {staff.map((member) => (
              <TableRow key={member.id}>
                <TableCell>
                  {/* Name leads; email is secondary under the name so long
                      demo/internal addresses never dominate the row (#189). */}
                  {renderName(member)}
                </TableCell>
                <TableCell>
                  {/* The description repeated under every row was wallpaper —
                      it stays one hover away and lives in the invite/edit flows. */}
                  <span title={getRoleDescription(member.role)}>
                    <StatusChip
                      tone={roleTone(member.role)}
                      label={getRoleLabel(member.role)}
                    />
                  </span>
                </TableCell>
                <TableCell>
                  <span className="text-ink-600">
                    {formatDate(member.created_at)}
                  </span>
                </TableCell>
                <TableCell>
                  {renderActions(member)}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        )}
      </div>
    </div>
  );
}
