#pragma once
#include "core/multiplayer_provider.hpp"
#include <atomic>
#include <mutex>
#include <thread>
#include <ixwebsocket/IXWebSocket.h>

namespace cg {

class CurrentGameProvider : public IMultiplayerProvider {
public:
    explicit CurrentGameProvider(EventQueue& queue);
    ~CurrentGameProvider() override;

    ProviderKind kind() const override { return ProviderKind::CurrentGame; }
    bool is_connected() const override { return connected_.load(); }

    void connect(const nlohmann::json& session, const nlohmann::json& config) override;
    void disconnect() override;
    void list_rooms(const std::string& mode, int limit) override;
    void create_room(const nlohmann::json& options) override;
    void join_room(const std::string& room_id, const std::string& password) override;
    void leave_room() override;
    void set_ready(bool ready) override;
    void start_matchmaking(const std::string& mode, int max_players) override;
    void cancel_matchmaking() override;
    void transfer_host(const std::string& target_uid) override;
    void send_relay(const nlohmann::json& body, const std::string& target, const std::string& channel) override;

private:
    void send_envelope(int op, const nlohmann::json& data);
    void on_message(const ix::WebSocketMessagePtr& msg);
    void start_heartbeat(int interval_sec);
    void stop_heartbeat();

    EventQueue& queue_;
    ix::WebSocket ws_;
    std::atomic<bool> connected_{false};
    std::atomic<bool> stop_hb_{true};
    std::atomic<uint64_t> seq_{0};
    std::thread hb_thread_;
    std::mutex mu_;
    nlohmann::json session_;
    nlohmann::json config_;
};

} // namespace cg
