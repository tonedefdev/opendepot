import * as React from "react";
import { notFound } from "next/navigation";
import Alert from "@mui/material/Alert";
import Box from "@mui/material/Box";
import AccountTreeIcon from "@mui/icons-material/AccountTree";
import PageHeader from "@/components/PageHeader";
import { SchematicDetail } from "@/components/schematics/SchematicDetail";
import {
  describeSchematicError,
  getSchematic,
  getSchematicPermissions,
  READ_ONLY_PERMISSIONS,
  SchematicsApiError,
  UPSTREAM_SCHEMATICS_BASE,
} from "@/lib/schematicsApi";
import { getServerSessionToken } from "@/lib/session";

export default async function SchematicDetailPage({
  params,
}: {
  params: Promise<{ namespace: string; name: string }>;
}) {
  const { namespace, name } = await params;
  const token = await getServerSessionToken();
  const options = { token, base: UPSTREAM_SCHEMATICS_BASE };

  try {
    const [schematic, permissions] = await Promise.all([
      getSchematic(namespace, name, options),
      getSchematicPermissions(options).catch(() => READ_ONLY_PERMISSIONS),
    ]);
    return (
      <Box sx={{ minHeight: "100vh" }}>
        <PageHeader
          icon={<AccountTreeIcon fontSize="small" />}
          title="Schematic"
          description={`${namespace}/${name}`}
        />
        <SchematicDetail schematic={schematic} permissions={permissions} />
      </Box>
    );
  } catch (err) {
    if (err instanceof SchematicsApiError && err.status === 404) {
      notFound();
    }
    return (
      <Box sx={{ minHeight: "100vh" }}>
        <PageHeader icon={<AccountTreeIcon fontSize="small" />} title="Schematic" />
        <Alert severity="error" sx={{ m: { xs: 2, sm: 3 } }}>
          {`Unable to load Schematic: ${describeSchematicError(err)}`}
        </Alert>
      </Box>
    );
  }
}
