table "projects" {
  schema = schema.public

  column "id" {
    type = uuid
    null = false
  }

  column "name" {
    type = text
    null = false
  }

  column "description" {
    type = text
    null = true
  }

  column "created_at" {
    type = timestamptz
    default = sql("NOW()")
  }

  column "updated_at" {
    type = timestamptz
    default = sql("NOW()")
  }

  primary_key {
    columns = [column.id]
  }
}