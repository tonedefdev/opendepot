import * as React from "react";
import Alert from "@mui/material/Alert";
import Box from "@mui/material/Box";
import AccountTreeIcon from "@mui/icons-material/AccountTree";
import PageHeader from "@/components/PageHeader";
import { SchematicCatalog } from "@/components/schematics/SchematicCatalog";
import {
  describeSchematicError,
  getSchematicPermissions,
  listSchematics,
  READ_ONLY_PERMISSIONS,
  type Schematic,
  type SchematicPermissions,
  UPSTREAM_SCHEMATICS_BASE,
} from "@/lib/schematicsApi";
import { getServerSessionToken } from "@/lib/session";

export default async function SchematicsCatalogPage() {
  const token = await getServerSessionToken();
  const options = { token, base: UPSTREAM_SCHEMATICS_BASE };

  let schematics: Schematic[] = [];
  let permissions: SchematicPermissions = READ_ONLY_PERMISSIONS;
  let fetchError: string | null = null;

  try {
    [schematics, permissions] = await Promise.all([
      listSchematics({}, options),
      getSchematicPermissions(options).catch(() => READ_ONLY_PERMISSIONS),
    ]);
  } catch (err) {
    fetchError = describeSchematicError(err);
  }

  return (
    <Box sx={{ minHeight: "100vh" }}>
      <PageHeader
        icon={<AccountTreeIcon fontSize="small" />}
        title="Schematics"
        description="Reusable assembly documents for the Tofu and Agent canvases."
      />
      {fetchError ? (
        <Alert severity="error" sx={{ m: { xs: 2, sm: 3 } }}>
          {`Unable to load Schematics: ${fetchError}`}
        </Alert>
      ) : (
        <SchematicCatalog schematics={schematics} permissions={permissions} />
      )}
    </Box>
  );
}
