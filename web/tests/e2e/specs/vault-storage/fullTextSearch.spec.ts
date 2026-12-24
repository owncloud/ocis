import { test } from "../../environment/test";
import * as api from '../../steps/api/api';
import * as ui from '../../steps/ui/index';

const userEntersvault = async (stepUser: string): Promise<void> => {
  await ui.userSwitchesToDriveMode({ stepUser });
  await ui.userAuthenticatesWithOTP({ stepUser, deviceName: 'test' });
  await ui.userIsInDriveMode({ stepUser });
};
