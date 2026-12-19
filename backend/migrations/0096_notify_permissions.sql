-- +migrate Up

-- Settings > Notifications: which channels the business uses per message type, its usage and its message log.
INSERT INTO permissions (name, description, module_name, is_active) SELECT 'can view notification settings', 'See which channels (WhatsApp, SMS, email) messages go by, the usage and the message log', 'Notification Settings', TRUE WHERE NOT EXISTS (SELECT 1 FROM permissions WHERE name = 'can view notification settings');
INSERT INTO permissions (name, description, module_name, is_active) SELECT 'can update notification settings', 'Turn WhatsApp, SMS and email on or off per message type, within what the provider allows', 'Notification Settings', TRUE WHERE NOT EXISTS (SELECT 1 FROM permissions WHERE name = 'can update notification settings');

-- roles and role_permissions force RLS, so each business is back-filled under its own app.tenant_id
-- +migrate StatementBegin
DO $$
DECLARE t record;
BEGIN
	FOR t IN SELECT id FROM public.tenants LOOP
		PERFORM set_config('app.tenant_id', t.id::text, true);
		INSERT INTO role_permissions (tenant_id, role_id, permission_id, permission)
		SELECT r.tenant_id, r.id, p.id, (r.name = 'Administrator' OR r.is_system)
		FROM roles r CROSS JOIN permissions p
		WHERE p.name IN ('can view notification settings', 'can update notification settings') AND r.tenant_id = t.id
		ON CONFLICT (role_id, permission_id) DO NOTHING;
	END LOOP;
END $$;
-- +migrate StatementEnd

-- +migrate Down

-- +migrate StatementBegin
DO $$
DECLARE t record;
BEGIN
	FOR t IN SELECT id FROM public.tenants LOOP
		PERFORM set_config('app.tenant_id', t.id::text, true);
		DELETE FROM role_permissions WHERE tenant_id = t.id AND permission_id IN (SELECT id FROM permissions WHERE name IN ('can view notification settings', 'can update notification settings'));
	END LOOP;
END $$;
-- +migrate StatementEnd

DELETE FROM permissions WHERE name IN ('can view notification settings', 'can update notification settings');
