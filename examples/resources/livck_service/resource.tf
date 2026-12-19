resource "livck_service" "website" {
  name       = "Website"
  check_type = "http"
  target     = "https://example.com"

  settings = {
    interval_seconds = 60
    config = jsonencode({
      method = "GET"
      conditions = [
        { field = "status_code", operator = "gte", value = 400, status = "down" }
      ]
    })
  }
}

# Own locations with reserves in rank order instead of the organization's.
resource "livck_service" "api" {
  name       = "API"
  check_type = "http"
  target     = "https://api.example.com/health"

  settings = {
    assigned_probes = ["ffm", "nbg"]
    reserve_probes  = ["hel"]
  }
}
