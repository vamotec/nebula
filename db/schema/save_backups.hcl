table "save_backups" {
  schema = schema.public

  column "id" {
    type = text
    null = false
  }

  column "timestamp" {
    type = timestamptz
    null = false
  }

  column "file_hash" {
    type = text
    null = false
  }

  column "storage_path" {
    type = text
    null = false
  }

  column "file_name" {
    type = text
    null = false
  }

  column "file_size" {
    type = bigint
    null = false
  }

  column "device_id" {
    type = text
    null = false
  }

  column "game_time" {
    type = integer
    default = 0
  }

  column "notes" {
    type = text
    null = true
  }

  column "created_at" {
    type = timestamptz
    default = sql("NOW()")
  }

  column "deleted_at" {
    type = timestamptz
    null = true
  }

  primary_key {
    columns = [column.id]
  }

  index "idx_save_backups_device_timestamp" {
    on {
      column = column.device_id
    }
    on {
      column = column.timestamp
      desc   = true
    }
  }

  index "idx_save_backups_timestamp" {
    on {
      column = column.timestamp
      desc   = true
    }
  }

  index "idx_save_backups_file_hash" {
    columns = [column.file_hash]
  }

  index "idx_save_backups_deleted" {
    columns = [column.deleted_at]
  }

  unique "unique_file_hash" {
    columns = [column.file_hash]
  }
}