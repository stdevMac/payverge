/**
 * Everyday jobs that ⌘K finds by ordinary words. Labels come from
 * `commandPalette.tasks.<id>`; keywords hold the English and Spanish words
 * people type, whatever language the dashboard is in.
 */
export interface TaskDef {
  id: string;
  iconKey: string;
  keywords: string[];
  /** Tab that must be open to this person. */
  tabKey?: string;
  /** The exact place, as a composite tab spec. */
  navSpec?: string;
  /** What a staff member needs. Owners may do everything. */
  permission?: string;
  ownerOnly?: boolean;
}

export const TASKS: TaskDef[] = [
  {
    id: "taxes",
    tabKey: "settings",
    navSpec: "settings?section=payments",
    permission: "settings:write",
    iconKey: "Settings",
    keywords: ["tax", "taxes", "vat", "gst", "service fee", "service charge", "cover charge", "impuesto", "impuestos", "iva", "cargo por servicio", "cubierto", "servicio de mesa"],
  },
  {
    id: "openingHours",
    tabKey: "business-page",
    navSpec: "business-page?section=operations",
    iconKey: "CalendarClock",
    keywords: ["opening hours", "business hours", "open", "close", "closed", "days off", "holiday", "horario de apertura", "horario", "apertura", "abrir", "cierre", "cerrado", "días cerrados", "feriado", "festivo"],
  },
  {
    id: "languages",
    tabKey: "settings",
    navSpec: "settings?section=localization",
    permission: "settings:write",
    iconKey: "Globe",
    keywords: ["language", "languages", "currency", "translate", "idioma", "idiomas", "lenguaje", "moneda", "traducir"],
  },
  {
    id: "refund",
    tabKey: "bills",
    navSpec: "bills?billTab=history",
    permission: "bills:refund",
    iconKey: "Receipt",
    keywords: ["refund", "money back", "void", "reembolso", "reembolsar", "devolver", "devolución", "anular"],
  },
  {
    id: "closeDrawer",
    tabKey: "cash-register",
    navSpec: "cash-register",
    permission: "cash_register:operate",
    iconKey: "Banknote",
    keywords: ["close drawer", "close cash drawer", "close register", "close the register", "close cash register", "count cash", "end of day", "cerrar caja", "cerrar la caja", "cierre de caja", "corte de caja", "arqueo"],
  },
  {
    id: "invite",
    tabKey: "staff",
    navSpec: "staff?sub=people",
    permission: "staff:invite",
    iconKey: "Users",
    keywords: ["invite", "add staff", "new employee", "waiter", "invitar", "agregar empleado", "añadir empleado", "mesero", "camarero", "mozo"],
  },
  {
    id: "removeStaff",
    tabKey: "staff",
    navSpec: "staff?sub=people",
    permission: "staff:delete",
    iconKey: "Users",
    keywords: ["delete staff", "remove staff", "delete", "fire", "eliminar empleado", "quitar empleado", "eliminar", "borrar"],
  },
  {
    id: "printOneCode",
    tabKey: "tables",
    navSpec: "tables",
    iconKey: "QrCode",
    keywords: ["print one code", "print one qr", "print table code", "replace code", "lost code", "imprimir un código", "imprimir un qr", "imprimir código", "reponer código"],
  },
  {
    id: "hideTable",
    tabKey: "tables",
    navSpec: "tables",
    permission: "tables:write",
    iconKey: "QrCode",
    keywords: ["delete table", "delete", "remove table", "deactivate table", "eliminar mesa", "eliminar", "borrar mesa", "desactivar mesa"],
  },
  {
    id: "deleteDish",
    tabKey: "menu",
    navSpec: "menu",
    permission: "menu:items",
    iconKey: "Utensils",
    keywords: ["delete dish", "delete item", "delete category", "delete", "remove dish", "eliminar plato", "eliminar", "borrar plato", "borrar"],
  },
  {
    id: "soldOut",
    tabKey: "menu",
    navSpec: "menu",
    permission: "menu:items",
    iconKey: "Utensils",
    keywords: ["sold out", "86", "out of stock", "unavailable", "hide dish", "agotado", "agotar", "sin stock", "no disponible"],
  },
  {
    id: "discount",
    tabKey: "menu",
    navSpec: "menu",
    permission: "menu:items",
    iconKey: "Utensils",
    keywords: ["discount", "offer", "special offer", "promotion", "happy hour", "descuento", "oferta", "promoción"],
  },
  {
    id: "stopOrders",
    tabKey: "settings",
    navSpec: "settings?section=profile",
    permission: "settings:write",
    iconKey: "ChefHat",
    keywords: ["stop orders", "pause orders", "disable ordering", "guest orders", "pausar pedidos", "parar pedidos", "detener pedidos", "dejar de recibir pedidos"],
  },
  {
    id: "logo",
    tabKey: "settings",
    navSpec: "settings?section=profile",
    permission: "settings:write",
    iconKey: "Settings",
    keywords: ["logo", "restaurant name", "logotipo", "nombre del restaurante"],
  },
  {
    id: "closeRestaurant",
    tabKey: "settings",
    navSpec: "settings?section=profile",
    ownerOnly: true,
    iconKey: "Settings",
    keywords: ["delete restaurant", "close restaurant", "delete business", "delete", "eliminar restaurante", "cerrar restaurante", "eliminar negocio", "eliminar", "borrar"],
  },
  {
    id: "connectPayments",
    tabKey: "plugins",
    navSpec: "plugins",
    iconKey: "CreditCard",
    keywords: ["mercado pago", "mercadopago", "stripe", "paypal", "card", "cards", "credit card", "online payments", "tarjeta", "tarjetas", "cobrar con tarjeta", "pagos en línea"],
  },
  {
    id: "payroll",
    tabKey: "accounting",
    navSpec: "accounting?sub=payroll",
    ownerOnly: true,
    iconKey: "FileText",
    keywords: ["payroll", "wages", "salary", "salaries", "pay staff", "sueldo", "sueldos", "salario", "salarios", "nómina", "pagar al personal"],
  },
  {
    id: "allergens",
    tabKey: "menu",
    navSpec: "menu",
    permission: "menu:items",
    iconKey: "Utensils",
    keywords: ["allergen", "allergens", "allergy", "gluten", "vegan", "alérgeno", "alérgenos", "alergia", "celíaco", "sin tacc", "vegano"],
  },
  {
    id: "password",
    ownerOnly: true,
    iconKey: "UserCircle",
    keywords: ["password", "change password", "contraseña", "clave", "cambiar contraseña"],
  },
  {
    id: "signOut",
    iconKey: "UserCircle",
    keywords: ["sign out", "log out", "logout", "exit", "cerrar sesión", "salir"],
  },
  {
    id: "help",
    iconKey: "CircleHelp",
    keywords: ["help", "support", "contact", "backup", "copia de seguridad", "respaldo", "ayuda", "soporte", "contacto"],
  },
];

/** The jobs this person may do. The tab itself is checked with the records. */
export function allowedTasks(
  isStaffUser: boolean,
  hasPermission: (permission: string) => boolean,
): TaskDef[] {
  if (!isStaffUser) return TASKS;
  return TASKS.filter(
    (task) =>
      !task.ownerOnly && (!task.permission || hasPermission(task.permission)),
  );
}
