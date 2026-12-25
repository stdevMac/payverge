/** @jest-environment jsdom */
import { render, screen } from "@testing-library/react";
import VenueDirectory from "../VenueDirectory";

it.each([
  ["en", "Owner sign-in", "Staff sign-in"],
  ["es", "Acceso de propietarios", "Acceso del equipo"],
  ["es-AR", "Acceso de dueños", "Acceso del equipo"],
])("sends owners and staff to their own sign-in (%s)", (locale, owner, staff) => {
  render(<VenueDirectory venues={[]} locale={locale} title="Venues" />);
  expect(screen.getByRole("link", { name: owner })).toHaveAttribute("href", "/dashboard");
  expect(screen.getByRole("link", { name: staff })).toHaveAttribute("href", "/staff/login");
});
