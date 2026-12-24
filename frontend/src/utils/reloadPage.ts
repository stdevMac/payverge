/** Full browser reload. Its own module so tests can stub it under jsdom. */
export function reloadPage(): void {
  window.location.reload();
}
