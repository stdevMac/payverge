/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import StaffSearchFilter from "./StaffSearchFilter";
import en from "@/i18n/messages/en/businessDashboard.json";
import es from "@/i18n/messages/es/businessDashboard.json";

it("keeps the role filter when the shown role is picked again", async () => {
  const setRoleFilter = jest.fn();
  render(
    <StaffSearchFilter
      searchQuery=""
      setSearchQuery={jest.fn()}
      roleFilter="all"
      setRoleFilter={setRoleFilter}
      filteredStaff={[]}
      filteredInvitations={[]}
      getRoleLabel={(role) => role}
      tString={(key) => key}
      clearSearch={jest.fn()}
    />,
  );
  const trigger = screen.getByRole("button", { name: /search\.filterByRole/ });
  await userEvent.click(trigger);
  await userEvent.click(
    within(await screen.findByRole("listbox")).getByRole("option", {
      name: "search.allRoles",
    }),
  );
  // An empty selection used to ask for the label of the role "undefined".
  expect(setRoleFilter).not.toHaveBeenCalled();
  await waitFor(() =>
    expect(trigger).toHaveAttribute("aria-expanded", "false"),
  );
});

it("has its own copy for the clear button in both operator languages", () => {
  expect(en.dashboard.staffManagement.search.clear).toBe("Clear search");
  expect(es.dashboard.staffManagement.search.clear).toBe("Limpiar búsqueda");
});
