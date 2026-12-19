# The locations every service uses unless it chooses its own. Declare this once.
resource "livck_organization_locations" "this" {
  default_probes = ["ffm", "hel"]

  # Stand in, in this order, when one of the locations above is suspended. With
  # exactly two locations the first reserve also measures as the third vote.
  default_reserve_probes = ["waw", "vie"]
}
