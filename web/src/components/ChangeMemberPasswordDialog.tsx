import { useEffect, useState } from "react";
import { toast } from "react-hot-toast";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { refreshAccessToken, userServiceClient } from "@/connect";
import useCurrentUser from "@/hooks/useCurrentUser";
import { handleError } from "@/lib/error";
import { User } from "@/types/proto/api/v1/user_service_pb";
import { redirectOnAuthFailure } from "@/utils/auth-redirect";
import { useTranslate } from "@/utils/i18n";

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  user?: User;
  onSuccess?: () => void;
}

function ChangeMemberPasswordDialog({ open, onOpenChange, user, onSuccess }: Props) {
  const t = useTranslate();
  const currentUser = useCurrentUser();
  const [saving, setSaving] = useState(false);
  const [newPassword, setNewPassword] = useState("");
  const [newPasswordAgain, setNewPasswordAgain] = useState("");

  useEffect(() => {
    if (!open) {
      setNewPassword("");
      setNewPasswordAgain("");
    }
  }, [open]);

  const handleCloseBtnClick = () => {
    onOpenChange(false);
  };

  const handleNewPasswordChanged = (e: React.ChangeEvent<HTMLInputElement>) => {
    const text = e.target.value as string;
    setNewPassword(text);
  };

  const handleNewPasswordAgainChanged = (e: React.ChangeEvent<HTMLInputElement>) => {
    const text = e.target.value as string;
    setNewPasswordAgain(text);
  };

  const handleSaveBtnClick = async () => {
    if (!user || saving) return;

    if (newPassword === "" || newPasswordAgain === "") {
      toast.error(t("message.fill-all"));
      return;
    }

    if (newPassword !== newPasswordAgain) {
      toast.error(t("message.new-password-not-match"));
      setNewPasswordAgain("");
      return;
    }

    setSaving(true);
    try {
      // Do not retain the submitted password in the React Query mutation cache.
      await userServiceClient.updateUser({
        user: {
          name: user.name,
          password: newPassword,
        },
        updateMask: { paths: ["password"] },
      });
      if (currentUser?.name === user.name) {
        // Public reads accept anonymous requests. Refresh before returning to a private list.
        try {
          await refreshAccessToken();
        } catch {
          redirectOnAuthFailure(true);
          return;
        }
      }
      toast(t("message.password-changed"));
      onSuccess?.();
      onOpenChange(false);
    } catch (error: unknown) {
      await handleError(error, toast.error, {
        context: "Change member password",
      });
    } finally {
      setSaving(false);
    }
  };

  if (!user) return null;

  return (
    <Dialog open={open} onOpenChange={(next) => !saving && onOpenChange(next)}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>
            {t("setting.account-section.change-password")} ({user.displayName})
          </DialogTitle>
        </DialogHeader>
        <div className="flex flex-col gap-4">
          <div className="grid gap-2">
            <Label htmlFor="newPassword">{t("auth.new-password")}</Label>
            <Input
              id="newPassword"
              type="password"
              autoComplete="new-password"
              disabled={saving}
              placeholder={t("auth.new-password")}
              value={newPassword}
              onChange={handleNewPasswordChanged}
            />
          </div>
          <div className="grid gap-2">
            <Label htmlFor="newPasswordAgain">{t("auth.repeat-new-password")}</Label>
            <Input
              id="newPasswordAgain"
              type="password"
              autoComplete="new-password"
              disabled={saving}
              placeholder={t("auth.repeat-new-password")}
              value={newPasswordAgain}
              onChange={handleNewPasswordAgainChanged}
            />
          </div>
        </div>
        <DialogFooter>
          <Button disabled={saving} variant="ghost" onClick={handleCloseBtnClick}>
            {t("common.cancel")}
          </Button>
          <Button disabled={saving} onClick={handleSaveBtnClick}>
            {t("common.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export default ChangeMemberPasswordDialog;
