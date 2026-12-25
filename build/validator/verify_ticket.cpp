// verify_ticket.cpp — ground-truth checker for Brawlback Lite generated
// tickets. It compiles the UNMODIFIED ManagedLaunchSchema.cpp from
// Brawlback-Dolphin and reports the exact parse result the stock binary's
// --validate-brawlback-ticket would produce.
//
// Usage: verify_ticket <ticket.json>
#include <cstdio>
#include <fstream>
#include <iostream>
#include <sstream>
#include <string>

#include <picojson.h>

#include "Core/ManagedLaunch/ManagedLaunchSchema.h"

int main(int argc, char** argv)
{
  if (argc != 2)
  {
    std::fprintf(stderr, "usage: %s <ticket.json>\n", argv[0]);
    return 2;
  }
  std::ifstream in(argv[1]);
  if (!in)
  {
    std::fprintf(stderr, "cannot open %s\n", argv[1]);
    return 2;
  }
  std::ostringstream ss;
  ss << in.rdbuf();
  std::string error;
  picojson::value root;
  if (picojson::parse(root, ss.str()) != "")
  {
    std::fprintf(stderr, "not valid JSON\n");
    return 1;
  }
  if (!root.is<picojson::object>())
  {
    std::fprintf(stderr, "ticket must be a JSON object\n");
    return 1;
  }
  auto parsed = Core::ManagedLaunch::ParseTicket(root);
  if (!parsed)
  {
    std::cout << "INVALID: " << parsed.error << "\n";
    return 1;
  }
  std::cout << "VALID: " << Core::ManagedLaunch::NormalizedSummary(root) << "\n";
  return 0;
}
