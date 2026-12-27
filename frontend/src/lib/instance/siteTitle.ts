import { siteNameOf } from "./instanceInfo";
import { getServerInstanceInfo } from "./serverInstance";

/** The name this instance gives itself (COMPANY_NAME, else PRODUCT_NAME). */
export async function getServerSiteName(): Promise<string> {
  return siteNameOf(await getServerInstanceInfo());
}

/** "Title | Site", without repeating a venue whose site has the same name. */
export function titleWithSite(title: string, siteName: string): string {
  return title === siteName ? title : `${title} | ${siteName}`;
}
