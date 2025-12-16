table "audit_logs" {
  schema = schema.public

  column "id" {
    type = serial
    null = false
  }

  column "timestamp" {
    type = timestamptz
    default = sql("NOW()")
  }

  column "user_id" {
    type = text
    null = false
  }

  column "action" {
    type = text
    null = false
  }

  column "resource_type" {
    type = text
    null = true
  }

  column "resource_id" {
    type = text
    null = true
  }

  column "ip_address" {
    type = text
    null = true
  }

  column "user_agent" {
    type = text
    null = true
  }

  column "result" {
    type = boolean
    null = true
  }

  column "error" {
    type = text
    null = true
  }

  column "duration_ms" {
    type = integer
    null = true
  }

  primary_key {
    columns = [column.id]
  }

  index "idx_audit_timestamp" {
    on {
      column = column.timestamp
      desc   = true
    }
  }

  index "idx_audit_user" {
    columns = [column.user_id]
  }
}