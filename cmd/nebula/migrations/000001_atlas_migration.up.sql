-- Set comment to schema: "public"
COMMENT ON SCHEMA "public" IS 'Nebula database - public schema';
-- Create "audit_logs" table
CREATE TABLE "public"."audit_logs" (
  "id" serial NOT NULL,
  "timestamp" timestamptz NOT NULL DEFAULT now(),
  "user_id" text NOT NULL,
  "action" text NOT NULL,
  "resource_type" text NULL,
  "resource_id" text NULL,
  "ip_address" text NULL,
  "user_agent" text NULL,
  "result" boolean NULL,
  "error" text NULL,
  "duration_ms" integer NULL,
  PRIMARY KEY ("id")
);
-- Create index "idx_audit_timestamp" to table: "audit_logs"
CREATE INDEX "idx_audit_timestamp" ON "public"."audit_logs" ("timestamp" DESC);
-- Create index "idx_audit_user" to table: "audit_logs"
CREATE INDEX "idx_audit_user" ON "public"."audit_logs" ("user_id");
-- Create "files" table
CREATE TABLE "public"."files" (
  "id" uuid NOT NULL,
  "path" text NOT NULL,
  "size" bigint NOT NULL,
  "content_type" text NULL,
  "checksum_md5" text NULL,
  "version" integer NOT NULL DEFAULT 1,
  "project_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "modified_at" timestamptz NOT NULL DEFAULT now(),
  "is_usd_file" boolean NOT NULL DEFAULT false,
  "refer" jsonb NULL,
  "layer_stack" jsonb NULL,
  "metadata" jsonb NULL,
  PRIMARY KEY ("id")
);
-- Create index "idx_files_modified" to table: "files"
CREATE INDEX "idx_files_modified" ON "public"."files" ("modified_at" DESC);
-- Create index "idx_files_path" to table: "files"
CREATE INDEX "idx_files_path" ON "public"."files" USING gin ((to_tsvector('english'::regconfig, path)));
-- Create index "idx_files_project" to table: "files"
CREATE INDEX "idx_files_project" ON "public"."files" ("project_id");
-- Create index "idx_files_refer" to table: "files"
CREATE INDEX "idx_files_refer" ON "public"."files" USING gin ("refer");
-- Create "projects" table
CREATE TABLE "public"."projects" (
  "id" uuid NOT NULL,
  "name" text NOT NULL,
  "description" text NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id")
);
-- Create "save_backups" table
CREATE TABLE "public"."save_backups" (
  "id" text NOT NULL,
  "timestamp" timestamptz NOT NULL,
  "file_hash" text NOT NULL,
  "storage_path" text NOT NULL,
  "file_name" text NOT NULL,
  "file_size" bigint NOT NULL,
  "device_id" text NOT NULL,
  "game_time" integer NOT NULL DEFAULT 0,
  "notes" text NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "deleted_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "unique_file_hash" UNIQUE ("file_hash")
);
-- Create index "idx_save_backups_deleted" to table: "save_backups"
CREATE INDEX "idx_save_backups_deleted" ON "public"."save_backups" ("deleted_at");
-- Create index "idx_save_backups_device_timestamp" to table: "save_backups"
CREATE INDEX "idx_save_backups_device_timestamp" ON "public"."save_backups" ("device_id", "timestamp" DESC);
-- Create index "idx_save_backups_file_hash" to table: "save_backups"
CREATE INDEX "idx_save_backups_file_hash" ON "public"."save_backups" ("file_hash");
-- Create index "idx_save_backups_timestamp" to table: "save_backups"
CREATE INDEX "idx_save_backups_timestamp" ON "public"."save_backups" ("timestamp" DESC);
-- Create "file_versions" table
CREATE TABLE "public"."file_versions" (
  "id" serial NOT NULL,
  "file_id" uuid NOT NULL,
  "version_id" text NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "author" text NULL,
  "size" bigint NULL,
  "checksum" text NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "fk_file_versions_file" FOREIGN KEY ("file_id") REFERENCES "public"."files" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_versions_file" to table: "file_versions"
CREATE INDEX "idx_versions_file" ON "public"."file_versions" ("file_id", "created_at" DESC);
