table "files" {
  schema = schema.public

  column "id" {
    type = uuid
    null = false
  }

  column "path" {
    type = text
    null = false
  }

  column "size" {
    type = bigint
    null = false
  }

  column "content_type" {
    type = text
    null = true
  }

  column "checksum_md5" {
    type = text
    null = true
  }

  column "version" {
    type = integer
    default = 1
  }

  column "project_id" {
    type = uuid
    null = false
  }

  column "created_at" {
    type = timestamptz
    default = sql("NOW()")
  }

  column "modified_at" {
    type = timestamptz
    default = sql("NOW()")
  }

  column "is_usd_file" {
    type = boolean
    default = false
  }

  column "refer" {
    type = jsonb
    null = true
  }

  column "layer_stack" {
    type = jsonb
    null = true
  }

  column "metadata" {
    type = jsonb
    null = true
  }

  primary_key {
    columns = [column.id]
  }

  index "idx_files_project" {
    columns = [column.project_id]
  }

  index "idx_files_path" {
    type = GIN
    on {
      expr = "to_tsvector('english', path)"
    }
  }

  index "idx_files_modified" {
    on {
      column = column.modified_at
      desc   = true
    }
  }

  index "idx_files_refer" {
    type = GIN
    columns = [column.refer]
  }
}