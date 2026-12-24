import { brandLinks, DEFAULT_BRAND_LINKS } from "@/config/brand";

/**
 * Where "Request help" goes: this install's own mailbox or support page, else
 * the guide for whoever runs it. The project's issue tracker is not a help desk
 * for a restaurant.
 */
export function requestHelpHref(): string {
  if (brandLinks.contactEmail) return `mailto:${brandLinks.contactEmail}`;
  if (brandLinks.supportUrl !== DEFAULT_BRAND_LINKS.supportUrl) {
    return brandLinks.supportUrl;
  }
  return `${brandLinks.repoUrl}/blob/main/docs/self-hosting/README.md`;
}
