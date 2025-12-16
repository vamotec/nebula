table "file_versions" {
  schema = schema.public

  column "id" {
    type = serial
    null = false
  }

  column "file_id" {
    type = uuid
    null = false
  }

  column "version_id" {
    type = text
    null = false
  }

  column "created_at" {
    type = timestamptz
    default = sql("NOW()")
  }

  column "author" {
    type = text
    null = true
  }

  column "size" {
    type = bigint
    null = true
  }

  column "checksum" {
    type = text
    null = true
  }

  primary_key {
    columns = [column.id]
  }

  foreign_key "fk_file_versions_file" {
    columns     = [column.file_id]
    ref_columns = [table.files.column.id]
    on_delete   = CASCADE
  }

  index "idx_versions_file" {
    on {
      column = column.file_id  # 默认ASC
    }
    on {
      desc = true
      column = column.created_at  # DESC
    }
  }
}