#include "core/http_client.hpp"
#include "core/crypto.hpp"

#include <ixwebsocket/IXHttpClient.h>
#include <ixwebsocket/IXNetSystem.h>
#include <mutex>
#include <thread>

namespace cg {

HttpClient::HttpClient(HttpConfig cfg) : cfg_(std::move(cfg)) {
    ix::initNetSystem();
}

void HttpClient::set_config(HttpConfig cfg) {
    std::lock_guard<std::mutex> lock(mu_);
    cfg_ = std::move(cfg);
    while (!cfg_.base_url.empty() && cfg_.base_url.back() == '/') {
        cfg_.base_url.pop_back();
    }
}

void HttpClient::set_clock_offset(int64_t offset_sec) {
    clock_offset_.store(offset_sec);
}

void HttpClient::set_access_token(const std::string& token) {
    std::lock_guard<std::mutex> lock(mu_);
    access_token_ = token;
}

void HttpClient::request_async(
    const std::string& method,
    const std::string& path_with_query,
    const nlohmann::json& body,
    bool use_auth,
    bool sign_hmac,
    std::function<void(HttpResult)> cb
) {
    std::thread([this, method, path_with_query, body, use_auth, sign_hmac, cb = std::move(cb)]() {
        auto res = request_sync(method, path_with_query, body, use_auth, sign_hmac);
        if (cb) cb(std::move(res));
    }).detach();
}

HttpResult HttpClient::request_sync(
    const std::string& method,
    const std::string& path_with_query,
    const nlohmann::json& body,
    bool use_auth,
    bool sign_hmac
) {
    HttpConfig cfg;
    std::string token;
    {
        std::lock_guard<std::mutex> lock(mu_);
        cfg = cfg_;
        token = access_token_;
    }

    ix::HttpClient client;
    auto args = client.createRequest();
    args->connectTimeout = 10;
    args->transferTimeout = 15;
    args->extraHeaders["Accept"] = "application/json";

    std::string body_str;
    if (!body.is_null() && method != "GET") {
        body_str = body.dump();
        args->extraHeaders["Content-Type"] = "application/json";
        args->body = body_str;
    }

    if (use_auth && !token.empty()) {
        args->extraHeaders["Authorization"] = "Bearer " + token;
    }

    if (sign_hmac && cfg.enable_hmac && !cfg.app_secret.empty()) {
        std::string ts = std::to_string(unix_now_sec() + clock_offset_.load());
        std::string nonce = generate_nonce();
        std::string sig = compute_request_signature(cfg.app_secret, method, path_with_query, ts, nonce, body_str);
        args->extraHeaders["X-CG-Game-Id"] = cfg.game_id;
        args->extraHeaders["X-CG-Timestamp"] = ts;
        args->extraHeaders["X-CG-Nonce"] = nonce;
        args->extraHeaders["X-CG-Signature"] = sig;
    }

    std::string url = cfg.base_url + path_with_query;
    ix::HttpResponsePtr resp;
    if (method == "GET") {
        resp = client.get(url, args);
    } else if (method == "POST") {
        resp = client.post(url, body_str, args);
    } else if (method == "PATCH") {
        resp = client.patch(url, body_str, args);
    } else if (method == "DELETE") {
        resp = client.Delete(url, args);
    } else {
        resp = client.request(url, method, body_str, args);
    }

    HttpResult out;
    if (!resp || resp->errorCode != ix::HttpErrorCode::Ok) {
        out.ok = false;
        out.code = -1;
        out.msg = resp ? resp->errorMsg : "network_error";
        return out;
    }
    out.status = resp->statusCode;
    auto parsed = nlohmann::json::parse(resp->body, nullptr, false);
    if (parsed.is_discarded() || !parsed.is_object()) {
        out.ok = false;
        out.code = resp->statusCode;
        out.msg = "invalid_json_response";
        return out;
    }
    out.code = parsed.value("code", resp->statusCode == 200 ? 0 : resp->statusCode);
    out.msg = parsed.value("msg", "");
    if (parsed.contains("data")) {
        out.data = parsed["data"];
    }
    out.ok = (out.code == 0 && resp->statusCode >= 200 && resp->statusCode < 300);
    return out;
}

} // namespace cg
