env "local" {
  src = "file://db/schema"
  url = "postgres://postgres:postgres@localhost:5433/postgres?sslmode=disable"

  dev = "docker://postgres/17-alpine/dev?search_path=public"

  migration {
    dir = "file://db/migrations"
  }

  # Lint规则
  lint {
    destructive {
      error = true  # 破坏性变更报错
    }
  }
}

# 开发环境
env "dev" {
  src = "file://db/schema"
  url = getenv("DATABASE_URL")

  migration {
    dir = "file://db/migrations"
  }

  lint {
    destructive {
      error = true
    }
  }
}

env "prod" {
  src = "file://db/schema"
  # 生产环境URL从环境变量读取
  url = getenv("DATABASE_URL")

  migration {
    dir = "file://db/migrations"
  }
}