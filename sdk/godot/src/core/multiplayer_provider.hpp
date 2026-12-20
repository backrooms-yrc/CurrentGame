#pragma once
#include <memory>
#include <string>
#include <nlohmann/json.hpp>
#include "core/event_queue.hpp"

namespace cg {

enum class ProviderKind {
    CurrentGame = 0,
    Photon = 1
};

class IMultiplayerProvider {
public:
    virtual ~IMultiplayerProvider() = default;
    virtual ProviderKind kind() const = 0;
    virtual bool is_connected() const = 0;

    virtual void connect(const nlohmann::json& session, const nlohmann::json& config) = 0;
    virtual void disconnect() = 0;
    virtual void list_rooms(const std::string& mode, int limit) = 0;
    virtual void create_room(const nlohmann::json& options) = 0;
    virtual void join_room(const std::string& room_id, const std::string& password) = 0;
    virtual void leave_room() = 0;
    virtual void set_ready(bool ready) = 0;
    virtual void start_matchmaking(const std::string& mode, int max_players) = 0;
    virtual void cancel_matchmaking() = 0;
    virtual void transfer_host(const std::string& target_uid) = 0;
    virtual void send_relay(const nlohmann::json& body, const std::string& target, const std::string& channel) = 0;
};

} // namespace cg
