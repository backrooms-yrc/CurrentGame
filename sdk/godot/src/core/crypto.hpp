#pragma once
#include <cstdint>
#include <string>
#include <vector>

namespace cg {

std::string sha256_hex(const std::string& data);
std::string hmac_sha256_hex(const std::string& key, const std::string& message);
std::string canonical_hmac_string(
    const std::string& method,
    const std::string& path_with_query,
    const std::string& timestamp,
    const std::string& nonce,
    const std::string& body
);
std::string compute_request_signature(
    const std::string& secret,
    const std::string& method,
    const std::string& path_with_query,
    const std::string& timestamp,
    const std::string& nonce,
    const std::string& body
);
std::string generate_nonce(size_t bytes = 12);
int64_t unix_now_sec();
int64_t unix_now_ms();

} // namespace cg
