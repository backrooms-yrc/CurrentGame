#pragma once
#include <atomic>
#include <functional>
#include <mutex>
#include <string>
#include <nlohmann/json.hpp>

namespace cg {

struct HttpConfig {
    std::string base_url = "http://127.0.0.1:3080";
    std::string game_id = "demo_game";
    std::string app_secret;
    std::string client_version = "1.0.0";
    std::string channel = "default";
    bool enable_hmac = true;
};

struct HttpResult {
    bool ok = false;
    int status = 0;
    int code = 0;
    std::string msg;
    nlohmann::json data;
};

class HttpClient {
public:
    explicit HttpClient(HttpConfig cfg);
    void set_config(HttpConfig cfg);
    void set_clock_offset(int64_t offset_sec);
    void set_access_token(const std::string& token);

    void request_async(
        const std::string& method,
        const std::string& path_with_query,
        const nlohmann::json& body,
        bool use_auth,
        bool sign_hmac,
        std::function<void(HttpResult)> cb
    );

    HttpResult request_sync(
        const std::string& method,
        const std::string& path_with_query,
        const nlohmann::json& body,
        bool use_auth,
        bool sign_hmac
    );

private:
    mutable std::mutex mu_;
    HttpConfig cfg_;
    std::string access_token_;
    std::atomic<int64_t> clock_offset_{0};
};

} // namespace cg
